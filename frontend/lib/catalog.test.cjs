const { test } = require("node:test")
const assert = require("node:assert/strict")
const { prepareCatalog } = require("./catalog.ts")
const { defaultConfig, validateCatalog, fieldOptions, reconcileConfig, settingError } = require("./catalog-settings.ts")
const { restoreProjectGraph } = require("./project-graph.ts")
const fixture = require("../../backend/shared/catalog/catalog.json")
const catalog = structuredClone(fixture)
const component = (kind) => catalog.components.find((entry) => entry.kind === kind)
const topology = () => ({
  nodes: ["control-plane", "worker", "cni"].map((type, index) => ({
    id: "n" + index, type, name: type === "control-plane" ? "cp-01" : type === "worker" ? "worker-01" : "CNI",
    properties: Object.fromEntries(Object.entries(defaultConfig(component(type))).map(([key, value]) => [key, String(value)])),
  })), edges: [],
})
test("server schemas determine fields, defaults, order and newly added settings", () => {
  const next = structuredClone(catalog)
  const worker = next.components.find((entry) => entry.kind === "worker")
  worker.settings_schema.properties.cpu.default = 12
  worker.settings_schema.properties.rack = { type: "string", title: "Rack", default: "zone-a" }
  worker.property_order.push("rack")
  const prepared = prepareCatalog(next)
  assert.equal(prepared.byKind.worker.fields.at(-1).label, "Rack")
  assert.equal(defaultConfig(prepared.byKind.worker).cpu, 12)
  assert.equal(defaultConfig(prepared.byKind.worker).rack, "zone-a")
  assert.deepEqual(validateCatalog(catalog, topology()), [])
})
test("malformed catalogs and broken references cannot replace the editor definitions", () => {
  for (const change of [
    (next) => next.components.push(next.components[0]),
    (next) => next.components[0].property_order.push("missing"),
    (next) => next.components[0].settings_schema.properties.hostname.default = 123,
    (next) => next.compatibility_rules[0].field = "missing",
  ]) {
    const next = structuredClone(catalog)
    change(next)
    assert.throws(() => prepareCatalog(next), /invalid/)
  }
})
test("settings validation enforces integer limits, enums, IPv4, CIDR and required values", () => {
  for (const [index, key, value] of [[1,"cpu","0"],[1,"cpu","4.5"],[1,"memory","Infinity"],[1,"cpu",""],[1,"ip","999.0.0.1"],[0,"podCidr","10.0.0.0/33"],[0,"hostname","bad host"]]) {
    const graph = topology()
    graph.nodes[index].properties[key] = value
    assert.ok(validateCatalog(catalog, graph).some((error) => error.field.endsWith("." + key)), key)
  }
  assert.equal(settingError({ type: "string", title: "Name", default: "", maxLength: 2 }, "🚢🚢"), null)
  assert.equal(settingError({ type: "integer", title: "Port", default: 6443, maximum: 65535 }, "65536"), "Maximum value is 65535.")
})
test("version and provider options use the Kubernetes compatibility matrix", () => {
  const cni = component("cni")
  const config = defaultConfig(cni)
  assert.deepEqual(fieldOptions(catalog, cni, "provider", config, ["1.37.1"]), ["calico"])
  assert.deepEqual(fieldOptions(catalog, cni, "version", { ...config, provider: "cilium" }, ["1.36.5"]), ["1.20.2"])
  assert.deepEqual(fieldOptions(catalog, cni, "encapsulation", { ...config, provider: "cilium" }), ["vxlan", "none"])
  const graph = topology()
  graph.nodes[2].properties.provider = "cilium"
  graph.nodes[2].properties.version = "1.20.2"
  assert.deepEqual(validateCatalog(catalog, graph), [])
  graph.nodes[0].properties.k8sVersion = "1.37.1"
  assert.ok(validateCatalog(catalog, graph).some((error) => /incompatible/.test(error.message)))
})
test("explicit provider edits reconcile dependent settings and preserve unrelated values", () => {
  const cni = component("cni")
  const config = { ...defaultConfig(cni), encapsulation: "ipip", custom: "keep" }
  const next = reconcileConfig(catalog, cni, config, "provider", "cilium", ["1.36.5"])
  assert.equal(next.version, "1.20.2")
  assert.equal(next.encapsulation, "vxlan")
  assert.equal(next.custom, "keep")
  assert.equal(config.version, "3.33.0")
})
test("old versions and unknown saved settings are preserved until explicitly edited", () => {
  const graph = topology()
  graph.nodes[0].properties.k8sVersion = "1.31.0"
  graph.nodes[1].properties.custom = "keep"
  const restored = restoreProjectGraph(graph, prepareCatalog(catalog).byKind)
  assert.equal(restored.nodes[0].data.config.k8sVersion, "1.31.0")
  assert.equal(restored.nodes[1].data.config.custom, "keep")
  assert.ok(validateCatalog(catalog, graph).some((error) => /catalog/.test(error.message)))
})

test("shared fixtures keep Inspector and Go catalog validation in agreement", () => {
  for (const fixture of require("../../backend/shared/catalog/testdata/validation.json")) {
    const paths = [...new Set(validateCatalog(catalog, fixture.topology).map((error) => error.field))].sort()
    assert.deepEqual(paths, [...fixture.expected_paths].sort(), fixture.name)
  }
})
