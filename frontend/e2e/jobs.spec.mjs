import { test, expect } from "@playwright/test"
import { readFileSync } from "node:fs"
import { analysisResponse } from "./analysis-fixture.mjs"
const catalog = JSON.parse(readFileSync(new URL("../../backend/shared/catalog/catalog.json", import.meta.url), "utf8"))
const userId = "2b0abc58-1df2-4f5e-9f11-9a529ef2c023"
const projectId = "3b0abc58-1df2-4f5e-9f11-9a529ef2c023"
const jobId = "4b0abc58-1df2-4f5e-9f11-9a529ef2c023"
async function fixture(page, cancel = false, execution = false) {
  let job, saved, cancelled = false
  const requests = []
  await page.addInitScript((userId) => {
    const now = Math.floor(Date.now() / 1000)
    localStorage.setItem("helmsman_token", "header." + btoa(JSON.stringify({ user_id: userId, sub: userId, email: "browser@example.com", role: "editor", iat: now - 5, exp: now + 3600 })) + ".signature")
  }, userId)
  await page.route("**/api/v1/**", async (route) => {
    const req = route.request(), url = new URL(req.url()), path = url.pathname
    requests.push(path)
    const json = (body, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) })
    if (path.endsWith("/execution/capabilities")) return json({enabled:execution})
    if (path.endsWith("/tasks")) return json({items:execution ? [{id:"task-1",step_id:"finalize",node_id:"",host:"10.88.0.10",stage:"9",scope:"cluster",artifact_path:"cluster/finalize.sh",status:"succeeded",exit_code:0,message:"Node readiness verified"}] : []})
    if (path.endsWith("/catalog")) return json(catalog)
    if (path.endsWith("/analyze")) return json(analysisResponse(req.postDataJSON().topology))
    if (path === "/api/v1/projects" && req.method() === "POST") {
      saved = { ...req.postDataJSON(), id: projectId, user_id: userId, revision: 7, status: "draft", created_at: new Date().toISOString(), updated_at: new Date().toISOString() }
      return json(saved, 201)
    }
    if (path === "/api/v1/jobs") {
      if (req.method() === "GET") return json(job ? [job] : [])
      expect(saved).toBeTruthy()
      expect(req.postDataJSON()).toEqual({ project_id: projectId, graph_revision: 7, mode: execution ? "execution" : "simulation", ...(execution ? {timeout_seconds:7200} : {}) })
      job = { id: jobId, project_id: projectId, user_id: userId, mode: execution ? "execution" : "simulation", phase:execution ? "execute" : "plan", status: "running", graph_revision: 7, topology: saved.topology, topology_hash: "captured", created_at: new Date().toISOString(), cancel_requested: false, error: "", result_code: "" }
      return json(job, 202)
    }
    if (path.endsWith("/cancel")) { cancelled = true; job = { ...job, status: "cancelled", cancel_requested: true, result_code: "cancelled" }; return json(job) }
    if (path.endsWith("/events")) {
      if (cancel && !cancelled) {
        return route.fulfill({ status: 200, contentType: "text/event-stream", body: ": heartbeat\n\n" })
      }
      job = { ...job, status: cancelled ? "cancelled" : "succeeded", result_code: cancelled ? "cancelled" : execution ? "installed" : "plan_verified" }
      const event = { sequence: 1, kind: "status", message: cancelled ? "Run cancelled" : execution ? "Declared Kubernetes nodes are Ready" : "Plan verified; hosts were not contacted", step_id: "", status: job.status, created_at: new Date().toISOString() }
      return route.fulfill({ status: 200, contentType: "text/event-stream", body: Number(url.searchParams.get("after")) >= 1 ? ": heartbeat\n\n" : "id: 1\nevent: job\ndata: " + JSON.stringify(event) + "\n\n" })
    }
    if (path.endsWith("/artifacts")) return json([])
    if (path.endsWith("/logs")) return route.fulfill({ status: 200, contentType: "application/x-ndjson", body: '{"message":"saved"}\n' })
    if (path === "/api/v1/jobs/" + jobId) return json(job)
    throw new Error("Unexpected route " + path)
  })
  await page.goto("/")
  await expect(page.getByRole("button", { name: "Simulate saved graph" })).toBeEnabled()
  return requests
}
test("simulation saves and captures the revision, shows persisted events and downloads logs", async ({ page }) => {
  const calls = await fixture(page)
  await page.getByRole("button", { name: "Simulate saved graph" }).click()
  const dialog = page.getByRole("dialog", { name: "Run history" })
  await expect(dialog).toBeVisible()
  await expect(dialog.getByLabel("Run events")).toContainText("Plan verified; hosts were not contacted")
  await expect(dialog.getByText("simulation · plan · succeeded · plan_verified", { exact: true })).toBeVisible()
  await expect(dialog.getByRole("button", { name: "Cancel run" })).toBeDisabled()
  const download = page.waitForEvent("download")
  await dialog.getByRole("button", { name: "Download logs" }).click()
  expect((await download).suggestedFilename()).toBe(jobId + ".jsonl")
  expect(calls.indexOf("/api/v1/projects")).toBeLessThan(calls.indexOf("/api/v1/jobs"))
})
test("cancellation waits for the server status and never shows success", async ({ page }) => {
  await fixture(page, true)
  await page.getByRole("button", { name: "Simulate saved graph" }).click()
  const dialog = page.getByRole("dialog", { name: "Run history" })
  await expect(dialog.getByRole("button", { name: "Cancel run" })).toBeEnabled()
  await dialog.getByRole("button", { name: "Cancel run" }).click()
  await expect(dialog.getByText("simulation · plan · cancelled · cancelled", { exact: true })).toBeVisible()
  await expect(dialog.getByLabel("Run events")).not.toContainText("Plan verified")
})

test("installation is disabled when server execution is not configured", async ({page}) => {
 await fixture(page)
 await expect(page.getByRole("button",{name:"Install on configured hosts"})).toBeDisabled()
})
test("execution requires confirmation, captures the revision and shows confirmed host exit codes", async ({page}) => {
 await fixture(page,false,true)
 await page.getByRole("button",{name:"Install on configured hosts"}).click()
 const confirmation=page.getByRole("dialog",{name:"Install saved graph"})
 await expect(confirmation).toBeVisible()
 await confirmation.getByRole("button",{name:"Start installation"}).click()
 const history=page.getByRole("dialog",{name:"Run history"})
 await expect(history.getByText("execution · execute · succeeded · installed",{exact:true})).toBeVisible()
 await expect(history.getByLabel("Host tasks")).toContainText("finalize · succeeded · exit 0")
 await expect(history.getByLabel("Run events")).toContainText("Declared Kubernetes nodes are Ready")
})
