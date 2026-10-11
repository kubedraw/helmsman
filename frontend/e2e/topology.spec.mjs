import { test, expect } from "@playwright/test"
import { generatedBundle } from "./bundle-fixture.mjs"
import { readFileSync } from "node:fs"
import { analysisResponse, failedAnalysis } from "./analysis-fixture.mjs"

const catalog = JSON.parse(readFileSync(new URL("../../backend/shared/catalog/catalog.json", import.meta.url), "utf8"))
const requestId = "7306d6c4-f70f-494c-85a5-1c17c684871a"
async function setup(page, { role = "editor", failFirst = false, diagnostics = () => [], corruptBundle = false, generationFailure = false } = {}) {
  const state = { graphs: [], generations: [], errors: [] }
  page.on("pageerror", (error) => state.errors.push(error.message))
  await page.addInitScript((role) => {
    const now = Math.floor(Date.now() / 1000), id = "2b0abc58-1df2-4f5e-9f11-9a529ef2c023"
    localStorage.setItem("helmsman_token", "header." + btoa(JSON.stringify({ user_id: id, sub: id, email: "topology@example.com", role, iat: now - 10, exp: now + 3600 })) + ".signature")
  }, role)
  await page.route("**/api/v1/**", async (route) => {
    if (new URL(route.request().url()).pathname === "/api/v1/execution/capabilities") return route.fulfill({status:200,contentType:"application/json",body:JSON.stringify({enabled:false})})
    const path = new URL(route.request().url()).pathname
    const json = (status, body) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) })
    if (path === "/api/v1/catalog") return json(200, catalog)
    if (path === "/api/v1/analyze") {
      const graph = route.request().postDataJSON().topology
      state.graphs.push(graph)
      if (failFirst && state.graphs.length === 1) return json(502, { error: { code: "upstream_unavailable", message: "Analysis unavailable" }, request_id: requestId })
      const result = analysisResponse(graph), errors = diagnostics(graph)
      return json(200, errors.length ? failedAnalysis(result, errors) : result)
    }
    if (path === "/api/v1/generate") {
      if (role === "viewer") throw new Error("Viewer requested generation")
      state.generations.push(route.request().postDataJSON())
      if (generationFailure && state.generations.length === 1) return json(400, { error: { code: "validation_failed", message: "Installation settings are invalid", details: [{ field: "nodes[1].properties.cri", message: "Runtime installation rejected." }] }, request_id: requestId })
      const bundle = generatedBundle(route.request().postDataJSON().topology)
      if (corruptBundle) bundle.artifacts[0].content += "tampered"
      return json(200, bundle)
    }
    throw new Error("Unexpected API request: " + path)
  })
  await page.goto("/")
  await expect(page.locator(".react-flow__node")).toHaveCount(5)
  return state
}
async function loadHA(page) {
  await page.getByRole("textbox", { name: "Project name" }).fill("HA draft")
  await page.getByRole("button", { name: "HA Template" }).click()
  await page.getByRole("dialog").getByRole("button", { name: "Discard and continue" }).click()
  await expect(page.locator(".react-flow__node")).toHaveCount(9)
  await expect(page.getByRole("button", { name: "Generate artifacts" })).toBeEnabled()
}
const panel = (page) => page.getByRole("region", { name: "Topology analysis" })

test("HA Template produces the Go-validated quorum and displays server application stages", async ({ page }) => {
  const state = await setup(page)
  await loadHA(page)
  await page.getByRole("button", { name: "Analysis", exact: true }).click()
  await expect(panel(page)).toContainText("HA topology ready")
  await expect(panel(page)).toContainText("quorum 2")
  await expect(panel(page)).toContainText("tolerates 1 member failures")
  await expect(panel(page).getByRole("list", { name: "Application stages" }).getByRole("listitem").first()).toContainText("Load Balancer")
  const graph = state.graphs.at(-1)
  expect(graph.nodes.filter((node) => node.type === "control-plane")).toHaveLength(3)
  expect(graph.nodes.filter((node) => node.type === "etcd")).toHaveLength(0)
  expect(new Set(graph.nodes.filter((node) => node.type === "control-plane").map((node) => node.properties.failureDomain)).size).toBe(3)
  expect(graph.edges).toHaveLength(16)
  expect(state.errors).toEqual([])
})
test("remote network diagnostics reach Inspector, remove the plan and block stale generation", async ({ page }) => {
  const state = await setup(page, { diagnostics: (graph) => {
    const index = graph.nodes.findIndex((node) => node.type === "control-plane" && node.properties.svcCidr === "10.244.0.0/16")
    return index === -1 ? [] : [{ field: "nodes[" + index + "].properties.svcCidr", message: "Pod and Service CIDRs must not overlap." }]
  } })
  await loadHA(page)
  await page.locator(".react-flow__node").filter({ hasText: "cp-01" }).click()
  await page.getByLabel("Service CIDR", { exact: true }).fill("10.244.0.0/16")
  await expect(page.getByRole("button", { name: "Generate artifacts" })).toBeDisabled()
  await expect(page.getByRole("complementary", { name: "Inspector" }).getByRole("alert")).toContainText("must not overlap")
  await page.getByRole("button", { name: "Analysis", exact: true }).click()
  await expect(panel(page)).toContainText("Resolve the errors")
  await expect(panel(page).getByRole("list", { name: "Application stages" })).toHaveCount(0)
  await page.getByLabel("Service CIDR", { exact: true }).fill("10.96.0.0/12")
  await expect(page.getByRole("button", { name: "Generate artifacts" })).toBeEnabled()
  await expect(panel(page).getByRole("list", { name: "Application stages" })).toBeVisible()
  expect(state.generations).toEqual([])
  expect(state.errors).toEqual([])
})
test("analysis outage blocks generation and retry restores the current plan", async ({ page }) => {
  const state = await setup(page, { failFirst: true })
  await page.getByRole("button", { name: "Analysis", exact: true }).click()
  await expect(panel(page).getByRole("alert")).toContainText(requestId)
  await expect(page.getByRole("button", { name: "Generate artifacts" })).toBeDisabled()
  await panel(page).getByRole("button", { name: "Retry analysis" }).click()
  await expect(page.getByRole("button", { name: "Generate artifacts" })).toBeEnabled()
  await expect(panel(page).getByRole("list", { name: "Application stages" })).toBeVisible()
  expect(state.graphs).toHaveLength(2)
  expect(state.errors).toEqual([])
})
test("viewer can analyze and inspect a plan while editing and generation stay disabled", async ({ page }) => {
  const state = await setup(page, { role: "viewer" })
  await page.getByRole("button", { name: "Analysis", exact: true }).click()
  await expect(panel(page).getByRole("list", { name: "Application stages" })).toBeVisible()
  await expect(page.getByRole("button", { name: "Generate artifacts" })).toBeDisabled()
  await expect(page.getByRole("button", { name: "HA Template" })).toBeDisabled()
  await panel(page).getByRole("button", { name: "Control Plane · cp-01", exact: true }).click()
  await expect(page.getByLabel("Advertise Address", { exact: true })).toBeDisabled()
  expect(state.generations).toEqual([])
  expect(state.errors).toEqual([])
})
test("generation displays server artifacts and order without simulating execution", async ({ page }) => {
  const state = await setup(page)
  await expect(page.getByRole("button", { name: "Generate artifacts" })).toBeEnabled()
  await page.getByRole("button", { name: "Generate artifacts" }).click()
  const console = page.getByRole("region", { name: "Generated plan and artifacts" })
  await expect(console).toContainText("Plan and artifacts are ready for review.")
  await expect(console).toContainText("To install this graph, save it and select Install on configured hosts.")
  await console.getByRole("tab", { name: "Installation order" }).click()
  await expect(console.getByRole("list", { name: "Installation steps" }).getByRole("listitem").first()).toContainText("Prepare Control Plane")
  await console.getByRole("tab", { name: /^Files/ }).click()
  await console.getByRole("navigation", { name: "Installation files" }).getByRole("button", { name: "hosts/cp-01/kubeadm-init.yaml", exact: true }).click()
  await expect(console).toContainText("Server kubeadm fixture")
  const downloadEvent = page.waitForEvent("download")
  await console.getByRole("button", { name: "Download bundle" }).click()
  const download = await downloadEvent
  expect(download.suggestedFilename()).toBe("helmsman-aaaaaaaaaaaa.tar")
  const archive = readFileSync(await download.path())
  expect(archive.toString()).toContain("Server kubeadm fixture")
  expect(archive.toString()).toContain("hosts/cp-01/kubeadm-init.yaml")
  await expect(page.locator(".react-flow__node").filter({ hasText: /\bready\b/i })).toHaveCount(0)
  expect(state.generations).toHaveLength(1)
  expect(state.generations[0]).not.toHaveProperty("kubernetes_version")
  expect(state.errors).toEqual([])
})


test("checksum failure prevents exporting a malformed installation bundle", async ({ page }) => {
  const state = await setup(page, { corruptBundle: true })
  await expect(page.getByRole("button", { name: "Generate artifacts" })).toBeEnabled()
  await page.getByRole("button", { name: "Generate artifacts" }).click()
  const console = page.getByRole("region", { name: "Generated plan and artifacts" })
  await expect(console).toContainText("checksum mismatch")
  await expect(console.getByRole("button", { name: "Download bundle" })).toBeDisabled()
  expect(state.errors).toEqual([])
})

test("generation field errors reach Inspector and clear after changing the configuration", async ({ page }) => {
  const state = await setup(page, { generationFailure: true })
  await page.locator(".react-flow__node").filter({ hasText: "cp-01" }).click()
  await expect(page.getByRole("button", { name: "Generate artifacts" })).toBeEnabled()
  await page.getByRole("button", { name: "Generate artifacts" }).click()
  await expect(page.getByRole("complementary", { name: "Inspector" }).getByRole("alert")).toContainText("Runtime installation rejected.")
  await expect(page.getByRole("region", { name: "Generated plan and artifacts" })).toContainText(requestId)
  await page.getByRole("combobox", { name: "Container Runtime" }).click()
  await page.getByRole("option", { name: "cri-o", exact: true }).click()
  await expect(page.getByRole("button", { name: "Generate artifacts" })).toBeEnabled()
  await page.getByRole("button", { name: "Generate artifacts" }).click()
  await expect(page.getByRole("region", { name: "Generated plan and artifacts" })).toContainText("Plan and artifacts are ready for review.")
  expect(state.errors).toEqual([])
})
