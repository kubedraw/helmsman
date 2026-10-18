import { mockBrowserSession } from "./session-fixture.mjs"
import { test, expect } from "@playwright/test"
import { analysisResponse } from "./analysis-fixture.mjs"
import { readFileSync } from "node:fs"
import { randomUUID } from "node:crypto"

const catalog = JSON.parse(readFileSync(new URL("../../backend/shared/catalog/catalog.json", import.meta.url), "utf8"))

const userId = "2b0abc58-1df2-4f5e-9f11-9a529ef2c023"
const requestId = "7306d6c4-f70f-494c-85a5-1c17c684871a"

async function fixture(page, { role = "editor", projects = [], sharedRecords, sharedHistory } = {}) {
  const records = sharedRecords ?? new Map(projects.map((project) => [project.id, structuredClone(project)]))
  const history = sharedHistory ?? new Map([...records.values()].map(project => [project.id, new Map([[project.revision, structuredClone(project)]])]))
  const capture = project => {
    if (!history.has(project.id)) history.set(project.id, new Map())
    if (!history.get(project.id).has(project.revision)) history.get(project.id).set(project.revision, structuredClone(project))
  }
  const revisionDTO = (project, full = false) => ({
    project_id: project.id, revision: project.revision, name: project.name, status: project.status,
    created_at: project.updated_at, actor_id: userId,
    ...(full ? {description: project.description, topology: project.topology ?? null} : {}),
  })
  const writes = []
  const errors = []
  let failSave = false
  let restoreFailure = 0
  page.on("pageerror", (error) => errors.push(error.message))
  const browserSession = mockBrowserSession(role)
  await page.route("**/api/v1/**", async (route) => {
    if (await browserSession(route)) return
    if (new URL(route.request().url()).pathname === "/api/v1/execution/capabilities") return route.fulfill({status:200,contentType:"application/json",body:JSON.stringify({enabled:false})})
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (path === "/api/v1/analyze") return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(analysisResponse(request.postDataJSON().topology)) })
    if (path === "/api/v1/catalog") return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(catalog) })
    if (!path.startsWith("/api/v1/projects")) {
      throw new Error("Unexpected API request: " + path)
    }
    const id = path.slice("/api/v1/projects/".length)
    const method = request.method()
    const json = (status, body) => route.fulfill({
      status, contentType: "application/json", headers: { "X-Request-ID": requestId },
      body: JSON.stringify(body),
    })
    const revisionPath = path.match(/^\/api\/v1\/projects\/([^/]+)\/revisions(?:\/(\d+)(\/restore)?)?$/)
    if (revisionPath) {
      const [,projectId,number,restore] = revisionPath
      const current = records.get(projectId)
      const versions = history.get(projectId)
      if (!current) return json(404, {error:{code:"not_found",message:"Project not found"},request_id:requestId})
      if (restore) {
        writes.push("RESTORE")
        if (restoreFailure) return json(restoreFailure,{error:{code:restoreFailure===409?"conflict":"internal_error",message:"Restore unavailable"},request_id:requestId})
        if (role === "viewer") return json(403,{error:{code:"forbidden",message:"Read only"},request_id:requestId})
        if (request.postDataJSON().expected_revision !== current.revision) return json(409,{error:{code:"conflict",message:"Project changed"},request_id:requestId})
        const old = versions?.get(Number(number))
        if (!old) return json(404,{error:{code:"not_found",message:"Revision not found"},request_id:requestId})
        const saved = {...current,name:old.name,description:old.description,topology:structuredClone(old.topology),status:old.status,revision:current.revision+1,updated_at:new Date().toISOString()}
        records.set(projectId,saved);capture(saved)
        return json(200,saved)
      }
      if (number) {
        const old = versions?.get(Number(number))
        return old ? json(200,revisionDTO(old,true)) : json(404,{error:{code:"not_found",message:"Revision not found"},request_id:requestId})
      }
      const before = Number(new URL(request.url()).searchParams.get("before") ?? Infinity)
      const items = [...(versions?.values() ?? [])].filter(item => item.revision < before).sort((a,b)=>b.revision-a.revision)
      const page = items.slice(0,20)
      return json(200,{items:page.map(item=>revisionDTO(item)),...(items.length>20?{next_before:page.at(-1).revision}:{})})
    }
    if (method === "GET") {
      return path === "/api/v1/projects" ? json(200, [...records.values()]) : json(200, records.get(id))
    }
    writes.push(method)
    if (role === "viewer") throw new Error("Viewer issued a write request")
    if (failSave && (method === "POST" || method === "PUT")) {
      return json(502, { error: { code: "upstream_unavailable", message: "Project service unavailable" }, request_id: requestId })
    }
    if (method === "DELETE") {
      if (Number(new URL(request.url()).searchParams.get("expected_revision")) !== records.get(id)?.revision) {
        return json(409, {error:{code:"conflict",message:"Project changed; open the server version before deleting"},request_id:requestId})
      }
      records.delete(id); history.delete(id)
      return route.fulfill({ status: 204 })
    }
    const previous = records.get(id)
    const { expected_revision, ...body } = request.postDataJSON()
    if (method === "PUT" && (!previous || expected_revision !== previous.revision)) {
      return json(409, { error: { code: "conflict", message: "Project changed" }, request_id: requestId })
    }
    const saved = {
      ...previous, ...body, revision: (previous?.revision ?? 0) + 1, id: previous?.id ?? randomUUID(), user_id: userId,
      status: "draft", created_at: previous?.created_at ?? new Date().toISOString(),
      updated_at: new Date().toISOString(),
    }
    records.set(saved.id, saved); capture(saved)
    return json(method === "POST" ? 201 : 200, saved)
  })
  await page.goto("/")
  await expect(page.getByRole("region", { name: "Project workspace" })).toBeVisible()
  await expect(page.locator(".react-flow__node")).toHaveCount(5)
  return { records, history, writes, errors, failSave: () => { failSave = true }, failRestore: status => { restoreFailure = status } }
}

const legacy = () => ({
  id: randomUUID(), user_id: userId, name: "Legacy project", description: "Without editor metadata",
  revision: 1, status: "draft", created_at: new Date().toISOString(), updated_at: new Date().toISOString(),
  topology: { nodes: [{ id: "legacy-worker", type: "worker", name: "old-host", properties: { cpu: "4" } }], edges: [] },
})
const bar = (page) => page.getByRole("region", { name: "Project workspace" })

test("create, save, open, reload and delete preserve the graph and configuration", async ({ page }) => {
  const state = await fixture(page)
  await page.getByRole("textbox", { name: "Project name" }).fill("Saved cluster")
  await page.getByRole("textbox", { name: "Project description" }).fill("Browser roundtrip")
  const worker = page.locator(".react-flow__node").filter({ hasText: "worker-01" })
  const nodeId = await worker.getAttribute("data-id")
  await worker.click()
  await page.getByLabel("Display Name").fill("Saved worker")
  await page.getByRole("spinbutton").first().fill("8")
  const box = await worker.boundingBox()
  await page.mouse.move(box.x + box.width / 2, box.y + 20)
  await page.mouse.down()
  await page.mouse.move(box.x + box.width / 2 - 65, box.y + 65, { steps: 8 })
  await page.mouse.up()
  await bar(page).getByRole("button", { name: "Create project" }).click()
  await expect(bar(page).getByRole("status")).toHaveText("Project saved.")
  const saved = structuredClone([...state.records.values()][0])
  const savedWorker = saved.topology.nodes.find((node) => node.id === nodeId)
  expect(savedWorker.label).toBe("Saved worker")
  expect(savedWorker.properties.cpu).toBe("8")
  expect(savedWorker.position).not.toEqual({ x: 720, y: 40 })
  expect(saved.topology.edges).toHaveLength(4)
  expect(saved.topology.viewport.zoom).toBeGreaterThan(0)

  await page.getByRole("textbox", { name: "Project description" }).fill("Updated description")
  await bar(page).getByRole("button", { name: "Save project" }).click()
  await expect(bar(page).getByRole("status")).toHaveText("Project saved.")
  await bar(page).getByRole("button", { name: "New", exact: true }).click()
  await expect(page.locator(".react-flow__node")).toHaveCount(0)
  await bar(page).getByRole("button", { name: "Projects", exact: true }).click()
  await page.getByRole("dialog", { name: "Your projects" }).getByRole("button", { name: "Open", exact: true }).click()
  await expect(page.getByRole("textbox", { name: "Project name" })).toHaveValue("Saved cluster")
  await expect(page.getByRole("textbox", { name: "Project description" })).toHaveValue("Updated description")
  await expect(page.locator(".react-flow__node")).toHaveCount(5)
  await expect(page.locator(".react-flow__edge")).toHaveCount(4)
  await page.reload()
  await expect(page.getByRole("textbox", { name: "Project name" })).toHaveValue("Saved cluster")
  const restored = page.locator('.react-flow__node[data-id="' + nodeId + '"]')
  await expect(restored).toBeVisible()
  const position = await restored.evaluate((node) => {
    const matrix = new DOMMatrix(getComputedStyle(node).transform)
    return { x: matrix.e, y: matrix.f }
  })
  expect(position.x).toBeCloseTo(savedWorker.position.x, 2)
  expect(position.y).toBeCloseTo(savedWorker.position.y, 2)
  const camera = await page.locator(".react-flow__viewport").evaluate((node) => {
    const matrix = new DOMMatrix(getComputedStyle(node).transform)
    return { x: matrix.e, y: matrix.f, zoom: matrix.a }
  })
  expect(camera.x).toBeCloseTo(saved.topology.viewport.x, 2)
  expect(camera.y).toBeCloseTo(saved.topology.viewport.y, 2)
  expect(camera.zoom).toBeCloseTo(saved.topology.viewport.zoom, 4)
  await restored.click()
  await expect(page.getByLabel("Display Name")).toHaveValue("Saved worker")
  await expect(page.getByRole("spinbutton").first()).toHaveValue("8")
  await page.getByRole("button", { name: /^Worker/ }).click()
  const ids = await page.locator(".react-flow__node").evaluateAll((nodes) => nodes.map((node) => node.dataset.id))
  expect(new Set(ids).size).toBe(6)
  await bar(page).getByRole("button", { name: "Save project" }).click()
  await expect(bar(page).getByRole("status")).toHaveText("Project saved.")
  await bar(page).getByRole("button", { name: "Delete current project" }).click()
  await page.getByRole("dialog", { name: "Delete project?" }).getByRole("button", { name: "Delete project", exact: true }).click()
  await expect(page.locator(".react-flow__node")).toHaveCount(0)
  expect(state.records.size).toBe(0)
  expect(state.writes).toEqual(["POST", "PUT", "PUT", "DELETE"])
  expect(state.errors).toEqual([])
})

test("viewer opens legacy graphs but cannot edit, save or delete", async ({ page }) => {
  const state = await fixture(page, { role: "viewer", projects: [legacy()] })
  await expect(page.getByRole("textbox", { name: "Project name" })).toBeDisabled()
  await expect(bar(page).getByRole("button", { name: "Create project" })).toBeDisabled()
  await expect(page.getByRole("button", { name: /^Worker/ })).toBeDisabled()
  await bar(page).getByRole("button", { name: "Projects", exact: true }).click()
  const library = page.getByRole("dialog", { name: "Your projects" })
  await expect(library.getByRole("button", { name: "Delete Legacy project" })).toBeDisabled()
  await library.getByRole("button", { name: "Open", exact: true }).click()
  await expect(page.locator(".react-flow__node")).toHaveCount(1)
  await page.locator(".react-flow__node").click()
  await expect(page.getByLabel("Display Name")).toBeDisabled()
  await expect(page.getByRole("button", { name: "Remove Node" })).toBeDisabled()
  await page.keyboard.press("Delete")
  await expect(page.locator(".react-flow__node")).toHaveCount(1)
  await page.getByRole("button", { name: "Analysis", exact: true }).click()
  const report = page.getByRole("region", { name: "Topology analysis" })
  await expect(report).toContainText("Incomplete cluster topology")
  await expect(report).toContainText("At least one control-plane is required.")
  await expect(report).not.toContainText("Single control-plane topology")
  expect(state.writes).toEqual([])
  expect(state.errors).toEqual([])
})

test("cancel keeps unsaved data and nested confirmation opens the requested project", async ({ page }) => {
  const state = await fixture(page, { projects: [legacy()] })
  await page.getByRole("textbox", { name: "Project name" }).fill("Unsaved draft")
  await bar(page).getByRole("button", { name: "New", exact: true }).click()
  await page.getByRole("dialog", { name: "Discard unsaved changes?" }).getByRole("button", { name: "Cancel" }).click()
  await expect(page.getByRole("textbox", { name: "Project name" })).toHaveValue("Unsaved draft")
  await bar(page).getByRole("button", { name: "Projects", exact: true }).click()
  await page.getByRole("dialog", { name: "Your projects" }).getByRole("button", { name: "Open", exact: true }).click()
  await page.getByRole("dialog", { name: "Discard unsaved changes?" }).getByRole("button", { name: "Discard and continue" }).click()
  await expect(page.getByRole("textbox", { name: "Project name" })).toHaveValue("Legacy project")
  await expect(page.locator(".react-flow__node")).toHaveCount(1)
  expect(state.errors).toEqual([])
})

test("a failed save preserves the draft and exposes the request ID", async ({ page }) => {
  const state = await fixture(page)
  state.failSave()
  await page.getByRole("textbox", { name: "Project name" }).fill("Keep my draft")
  await bar(page).getByRole("button", { name: "Create project" }).click()
  await expect(bar(page).getByRole("alert")).toContainText(requestId)
  await expect(bar(page).getByRole("status")).toHaveText("Unsaved changes")
  await expect(page.getByRole("textbox", { name: "Project name" })).toHaveValue("Keep my draft")
  await expect(page.locator(".react-flow__node")).toHaveCount(5)
  expect(state.records.size).toBe(0)
  expect(state.errors).toEqual([])
})


test("two tabs keep the losing graph and save a separate copy without replacing the winner", async ({ page, context }) => {
  const first = await fixture(page)
  await page.getByRole("textbox", { name: "Project name" }).fill("Shared cluster")
  await bar(page).getByRole("button", { name: "Create project" }).click()
  await expect(bar(page).getByRole("status")).toHaveText("Project saved.")
  const originalId = [...first.records.keys()][0]
  const other = await context.newPage()
  const second = await fixture(other, { sharedRecords: first.records })
  await expect(other.getByRole("textbox", { name: "Project name" })).toHaveValue("Shared cluster")
  await page.getByRole("textbox", { name: "Project name" }).fill("Winner")
  await bar(page).getByRole("button", { name: "Save project" }).click()
  await expect(bar(page).getByRole("status")).toHaveText("Project saved.")
  await other.getByRole("textbox", { name: "Project name" }).fill("Keep my graph")
  await other.getByRole("button", { name: /^Worker/ }).click()
  await expect(other.locator(".react-flow__node")).toHaveCount(6)
  await bar(other).getByRole("button", { name: "Save project" }).click()
  await expect(bar(other).getByRole("alert")).toContainText(requestId)
  await expect(bar(other).getByRole("button", { name: "Save project" })).toBeDisabled()
  await expect(other.locator(".react-flow__node")).toHaveCount(6)
  expect(first.records.get(originalId).name).toBe("Winner")
  expect(first.records.get(originalId).topology.nodes).toHaveLength(5)
  expect(first.records.get(originalId).revision).toBe(2)
  await bar(other).getByRole("button", { name: "Save as copy" }).click()
  await expect(bar(other).getByRole("status")).toHaveText("Project saved as a separate copy.")
  await expect(other.getByRole("textbox", { name: "Project name" })).toHaveValue("Keep my graph (copy)")
  expect(first.records.size).toBe(2)
  const copy = [...first.records.values()].find(project => project.id !== originalId)
  expect(copy.topology.nodes).toHaveLength(6)
  expect(copy.revision).toBe(1)
  expect(first.records.get(originalId).name).toBe("Winner")
  await other.reload()
  await expect(other.getByRole("textbox", { name: "Project name" })).toHaveValue("Keep my graph (copy)")
  await expect(other.locator(".react-flow__node")).toHaveCount(6)
  expect([...first.errors, ...second.errors]).toEqual([])
})

test("conflict reload requires confirmation and opens the latest server revision", async ({ page, context }) => {
  const first = await fixture(page)
  await bar(page).getByRole("button", { name: "Create project" }).click()
  await expect(bar(page).getByRole("status")).toHaveText("Project saved.")
  const other = await context.newPage()
  const second = await fixture(other, { sharedRecords: first.records })
  await page.getByRole("textbox", { name: "Project description" }).fill("Latest server description")
  await bar(page).getByRole("button", { name: "Save project" }).click()
  await expect(bar(page).getByRole("status")).toHaveText("Project saved.")
  await other.getByRole("textbox", { name: "Project description" }).fill("Keep until confirmed")
  await bar(other).getByRole("button", { name: "Save project" }).click()
  await expect(bar(other).getByRole("alert")).toContainText("Your local changes")
  await bar(other).getByRole("button", { name: "Open server version" }).click()
  const confirmation = other.getByRole("dialog", { name: "Open server version?" })
  await confirmation.getByRole("button", { name: "Cancel", exact: true }).click()
  await expect(other.getByRole("textbox", { name: "Project description" })).toHaveValue("Keep until confirmed")
  await bar(other).getByRole("button", { name: "Open server version" }).click()
  await confirmation.getByRole("button", { name: "Discard and continue" }).click()
  await expect(other.getByRole("textbox", { name: "Project description" })).toHaveValue("Latest server description")
  await expect(bar(other).getByRole("alert")).toHaveCount(0)
  await expect(bar(other)).toContainText("Revision 2")
  await other.getByRole("textbox", { name: "Project description" }).fill("Saved after reload")
  await bar(other).getByRole("button", { name: "Save project" }).click()
  await expect(bar(other).getByRole("status")).toHaveText("Project saved.")
  expect([...first.records.values()][0].revision).toBe(3)
  expect([...first.errors, ...second.errors]).toEqual([])
})


test("project history previews without losing a draft and restores as a new saved revision", async ({ page }) => {
  const state=await fixture(page)
  await page.getByRole("textbox",{name:"Project name"}).fill("Original cluster")
  await bar(page).getByRole("button",{name:"Create project"}).click()
  await expect(bar(page).getByRole("status")).toHaveText("Project saved.")
  await page.getByRole("button",{name:/^Worker/}).click()
  await page.getByRole("textbox",{name:"Project name"}).fill("Updated cluster")
  await bar(page).getByRole("button",{name:"Save project"}).click()
  await expect(bar(page).getByRole("status")).toHaveText("Project saved.")
  await expect(page.locator(".react-flow__node")).toHaveCount(6)
  await page.getByRole("textbox",{name:"Project name"}).fill("Unsaved draft")
  await bar(page).getByRole("button",{name:"History",exact:true}).click()
  const dialog=page.getByRole("dialog",{name:"Project history"})
  await dialog.getByRole("button",{name:"View revision 1",exact:true}).click()
  const preview=dialog.getByRole("region",{name:"Revision preview"})
  await expect(preview).toContainText("Original cluster")
  await expect(preview).toContainText("5 nodes")
  await expect(page.locator("#project-name")).toHaveValue("Unsaved draft")
  await preview.getByRole("button",{name:"Restore revision",exact:true}).click()
  const confirmation=page.getByRole("dialog",{name:"Restore saved revision?"})
  await expect(confirmation).toContainText("unsaved local changes will be discarded")
  await confirmation.getByRole("button",{name:"Cancel",exact:true}).click()
  await expect(page.locator("#project-name")).toHaveValue("Unsaved draft")
  await expect(page.locator(".react-flow__node")).toHaveCount(6)
  await preview.getByRole("button",{name:"Restore revision",exact:true}).click()
  await confirmation.getByRole("button",{name:"Restore revision",exact:true}).click()
  await expect(dialog).toBeHidden()
  await expect(page.getByRole("textbox",{name:"Project name"})).toHaveValue("Original cluster")
  await expect(page.locator(".react-flow__node")).toHaveCount(5)
  await expect(bar(page).getByRole("status")).toHaveText("Revision 1 restored as revision 3.")
  await bar(page).getByRole("button",{name:"History",exact:true}).click()
  await dialog.getByRole("button",{name:"View revision 2",exact:true}).click()
  await expect(preview).toContainText("Updated cluster")
  await expect(preview).toContainText("6 nodes")
  await dialog.getByRole("button",{name:"Close dialog",exact:true}).click()
  await page.reload()
  await expect(page.getByRole("textbox",{name:"Project name"})).toHaveValue("Original cluster")
  await expect(page.locator(".react-flow__node")).toHaveCount(5)
  expect([...state.history.values()][0].size).toBe(3)
  expect(state.errors).toEqual([])
})

test("history is read-only for viewers",async({page})=>{
 const state=await fixture(page,{role:"viewer",projects:[legacy()]})
 await bar(page).getByRole("button",{name:"Projects",exact:true}).click()
 await page.getByRole("dialog",{name:"Your projects"}).getByRole("button",{name:"Open",exact:true}).click()
 await bar(page).getByRole("button",{name:"History",exact:true}).click()
 const dialog=page.getByRole("dialog",{name:"Project history"})
 await dialog.getByRole("button",{name:"View revision 1",exact:true}).click()
 await expect(dialog.getByRole("button",{name:"Restore revision",exact:true})).toBeDisabled()
 expect(state.writes).toEqual([])
 expect(state.errors).toEqual([])
})

for(const status of [503,409]){
 test("restore failure "+status+" retains local graph and displays the request ID",async({page})=>{
  const state=await fixture(page)
  await bar(page).getByRole("button",{name:"Create project"}).click()
  await expect(bar(page).getByRole("status")).toHaveText("Project saved.")
  await page.getByRole("textbox",{name:"Project name"}).fill("Keep my draft")
  await page.getByRole("button",{name:/^Worker/}).click()
  state.failRestore(status)
  await bar(page).getByRole("button",{name:"History",exact:true}).click()
  const dialog=page.getByRole("dialog",{name:"Project history"})
  await dialog.getByRole("button",{name:"View revision 1",exact:true}).click()
  await dialog.getByRole("button",{name:"Restore revision",exact:true}).click()
  await page.getByRole("dialog",{name:"Restore saved revision?"}).getByRole("button",{name:"Restore revision",exact:true}).click()
  if(status===503) await dialog.getByRole("button",{name:"Close dialog",exact:true}).click()
  await expect(bar(page).getByRole("alert")).toContainText(requestId)
  await expect(page.getByRole("textbox",{name:"Project name"})).toHaveValue("Keep my draft")
  await expect(page.locator(".react-flow__node")).toHaveCount(6)
  await expect(bar(page).getByRole("status")).toHaveText("Unsaved changes")
  if(status===409) await expect(bar(page).getByRole("button",{name:"Save as copy"})).toBeVisible()
  expect([...state.records.values()][0].revision).toBe(1)
  expect(state.errors).toEqual([])
 })
}

test("a stale deletion preserves the winner and the local draft until the server version is opened",async({page,context})=>{
 const first=await fixture(page)
 await page.getByRole("textbox",{name:"Project name"}).fill("Shared deletion")
 await bar(page).getByRole("button",{name:"Create project"}).click()
 await expect(bar(page).getByRole("status")).toHaveText("Project saved.")
 const originalId=[...first.records.keys()][0]
 const other=await context.newPage()
 const second=await fixture(other,{sharedRecords:first.records})
 await other.getByRole("textbox",{name:"Project description"}).fill("My unsaved text")
 await bar(other).getByRole("button",{name:"Delete current project"}).click()
 const confirmation=other.getByRole("dialog",{name:"Delete project?"})
 await expect(confirmation).toContainText("revision 1")
 await page.getByRole("textbox",{name:"Project name"}).fill("Winner stays")
 await bar(page).getByRole("button",{name:"Save project"}).click()
 await expect(bar(page).getByRole("status")).toHaveText("Project saved.")
 await confirmation.getByRole("button",{name:"Delete project",exact:true}).click()
 await expect(bar(other).getByRole("alert")).toContainText(requestId)
 await expect(other.getByRole("textbox",{name:"Project description"})).toHaveValue("My unsaved text")
 await expect(bar(other).getByRole("button",{name:"Delete current project"})).toBeDisabled()
 expect(first.records.get(originalId).name).toBe("Winner stays")
 expect(first.records.get(originalId).revision).toBe(2)
 await bar(other).getByRole("button",{name:"Open server version"}).click()
 await other.getByRole("dialog",{name:"Open server version?"}).getByRole("button",{name:"Discard and continue"}).click()
 await expect(other.getByRole("textbox",{name:"Project name"})).toHaveValue("Winner stays")
 await bar(other).getByRole("button",{name:"Delete current project"}).click()
 await expect(confirmation).toContainText("revision 2")
 await confirmation.getByRole("button",{name:"Delete project",exact:true}).click()
 await expect(bar(other).getByRole("status")).toHaveText("Project deleted.")
 expect(first.records.size).toBe(0)
 expect([...first.errors,...second.errors]).toEqual([])
})
