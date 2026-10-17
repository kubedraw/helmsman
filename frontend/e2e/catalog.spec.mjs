import { test, expect } from "@playwright/test"
import { analysisResponse } from "./analysis-fixture.mjs"
import { readFileSync } from "node:fs"

const baseCatalog = JSON.parse(readFileSync(new URL("../../backend/shared/catalog/catalog.json", import.meta.url), "utf8"))
async function setup(page, catalog = structuredClone(baseCatalog), failFirst = false) {
  const errors = []
  page.on("pageerror", (error) => errors.push(error.message))
  await page.addInitScript(() => {
    const now = Math.floor(Date.now() / 1000)
    const id = "2b0abc58-1df2-4f5e-9f11-9a529ef2c023"
    localStorage.setItem("helmsman_token", "header." + btoa(JSON.stringify({ user_id: id, sub: id, email: "catalog@example.com", role: "editor", iat: now - 10, exp: now + 3600 })) + ".signature")
  })
  let calls = 0
  await page.route("**/api/v1/**", async (route) => {
    if (new URL(route.request().url()).pathname === "/api/v1/execution/capabilities") return route.fulfill({status:200,contentType:"application/json",body:JSON.stringify({enabled:false})})
    if (route.request().url().endsWith("/api/v1/analyze")) return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(analysisResponse(route.request().postDataJSON().topology)) })
    if (!route.request().url().endsWith("/api/v1/catalog")) throw new Error("Unexpected API request")
    calls++
    if (failFirst && calls === 1) return route.fulfill({
      status: 502, contentType: "application/json",
      body: JSON.stringify({ error: { code: "upstream_unavailable", message: "Catalog unavailable" }, request_id: "7306d6c4-f70f-494c-85a5-1c17c684871a" }),
    })
    return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(catalog) })
  })
  await page.goto("/")
  return errors
}
test("Inspector uses server labels, bounds, defaults and additional schema fields", async ({ page }) => {
  const catalog = structuredClone(baseCatalog)
  const worker = catalog.components.find((component) => component.kind === "worker")
  worker.settings_schema.properties.cpu = { ...worker.settings_schema.properties.cpu, title: "CPU budget", default: 6, maximum: 12 }
  worker.settings_schema.properties.rack = { type: "string", title: "Rack", default: "zone-a" }
  worker.property_order.push("rack")
  const errors = await setup(page, catalog)
  await page.locator(".react-flow__node").filter({ hasText: "worker-01" }).click()
  await expect(page.getByLabel("CPU budget")).toHaveValue("6")
  await expect(page.getByLabel("CPU budget")).toHaveAttribute("max", "12")
  await expect(page.getByLabel("Rack", { exact: true })).toHaveValue("zone-a")
  await page.getByLabel("CPU budget").fill("13")
  await expect(page.getByRole("complementary", { name: "Inspector" }).getByRole("alert")).toContainText("Maximum value is 12.")
  await expect(page.getByRole("button", { name: "Generate artifacts" })).toBeDisabled()
  expect(errors).toEqual([])
})
test("provider edits adjust related fields and incompatible choices are disabled", async ({ page }) => {
  const errors = await setup(page)
  await page.locator(".react-flow__node").filter({ hasText: "CNI Plugin" }).click()
  await page.getByRole("combobox", { name: "Encapsulation", exact: true }).click()
  await page.getByRole("option", { name: "ipip", exact: true }).click()
  await page.getByRole("combobox", { name: "Provider", exact: true }).click()
  await page.getByRole("option", { name: "cilium", exact: true }).click()
  await expect(page.getByRole("combobox", { name: "Component Version" })).toContainText("1.20.2")
  await expect(page.getByRole("combobox", { name: "Encapsulation" })).toContainText("vxlan")
  await page.getByRole("combobox", { name: "Encapsulation" }).click()
  await expect(page.getByRole("option", { name: /ipip/ })).toBeDisabled()
  await page.keyboard.press("Escape")
  await page.locator(".react-flow__node").filter({ hasText: "Control Plane" }).click()
  await page.getByRole("combobox", { name: "Kubernetes Version" }).click()
  await page.getByRole("option", { name: "1.37.1", exact: true }).click()
  await page.locator(".react-flow__node").filter({ hasText: "CNI Plugin" }).click()
  await expect(page.getByRole("complementary", { name: "Inspector" }).getByRole("alert")).toContainText("incompatible with Kubernetes 1.37.1")
  await page.getByRole("combobox", { name: "Provider", exact: true }).click()
  await expect(page.getByRole("option", { name: /cilium/ })).toBeDisabled()
  await page.getByRole("option", { name: "calico", exact: true }).click()
  await expect(page.getByRole("combobox", { name: "Component Version" })).toContainText("3.33.0")
  await expect(page.getByRole("complementary", { name: "Inspector" }).getByRole("alert")).toHaveCount(0)
  expect(errors).toEqual([])
})
test("catalog failure shows the request ID and retry loads the editor", async ({ page }) => {
  const errors = await setup(page, structuredClone(baseCatalog), true)
  await expect(page.getByRole("main").getByRole("alert")).toContainText("7306d6c4-f70f-494c-85a5-1c17c684871a")
  await expect(page.locator(".react-flow__node")).toHaveCount(0)
  await page.getByRole("button", { name: "Retry catalog" }).click()
  await expect(page.locator(".react-flow__node")).toHaveCount(5)
  expect(errors).toEqual([])
})
