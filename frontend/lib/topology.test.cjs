const { test } = require("node:test")
const assert = require("node:assert/strict")
const { prepareCatalog } = require("./catalog.ts")
const { createHATemplate } = require("./topology-template.ts")
const { toBackendTopology } = require("./api.ts")
const { TopologyAnalysis, verifyAnalysis } = require("./topology-analysis.ts")
const { ApiError } = require("./http.ts")
const catalog = require("../../backend/shared/catalog/catalog.json")
const haGraph = require("../../backend/shared/topology/testdata/ha-template.json")
const haResult = require("../../backend/shared/topology/testdata/ha-template-analysis.json")
const single = require("../../backend/shared/topology/testdata/single.json")
const singleResult = require("../../backend/shared/topology/testdata/single-analysis.json")
const tick = () => new Promise((resolve) => setTimeout(resolve, 10))
function deferred() {
  let resolve, reject
  const promise = new Promise((yes, no) => { resolve = yes; reject = no })
  return { promise, resolve, reject }
}

test("HA Template matches the graph validated by Go, including quorum, domains and fanout", () => {
  let index = 0
  const graph = createHATemplate(prepareCatalog(structuredClone(catalog)).byKind, () => "n" + ++index)
  assert.deepEqual(toBackendTopology(graph.nodes, graph.edges), haGraph)
  assert.equal(graph.nodes.filter((node) => node.data.kind === "control-plane").length, 3)
  assert.equal(graph.nodes.filter((node) => node.data.kind === "etcd").length, 0)
  assert.equal(verifyAnalysis(haResult, haGraph).ha.resilient, true)
})
test("template defaults use the current server catalog and independent settings objects", () => {
  const next = structuredClone(catalog)
  next.components.find((node) => node.kind === "worker").settings_schema.properties.cpu.default = 12
  next.components.find((node) => node.kind === "control-plane").settings_schema.properties.k8sVersion.default = "1.35.9"
  const prepared = prepareCatalog(next)
  const graph = createHATemplate(prepared.byKind)
  const workers = graph.nodes.filter((node) => node.data.kind === "worker")
  workers[0].data.config.cpu = 24
  assert.equal(workers[1].data.config.cpu, 12)
  assert.equal(graph.nodes.find((node) => node.data.kind === "control-plane").data.config.k8sVersion, "1.35.9")
  assert.equal(prepared.byKind.worker.settings_schema.properties.cpu.default, 12)
})
test("analysis verifies server order, stages and prerequisites without client graph rules", () => {
  assert.equal(verifyAnalysis(singleResult, single).valid, true)
  for (const change of [
    (result) => result.node_order.push(result.node_order[0]),
    (result) => result.stages[0].node_ids.push("unknown"),
    (result) => result.dependencies[0].depends_on.push(result.dependencies.at(-1).node_id),
    (result) => result.bootstrap_node_id = "w1",
    (result) => result.dependencies.pop(),
  ]) {
    const result = structuredClone(singleResult)
    change(result)
    assert.throws(() => verifyAnalysis(result, single), /invalid topology analysis/)
  }
})
test("semantic failures require diagnostics and never expose a partial server plan", () => {
  const failed = { ...structuredClone(singleResult), valid: false, errors: [{ field: "edges[0]", message: "invalid" }], node_order: [], stages: [], dependencies: [] }
  assert.equal(verifyAnalysis(failed, single).valid, false)
  assert.throws(() => verifyAnalysis({ ...failed, errors: [] }, single), /invalid/)
  assert.throws(() => verifyAnalysis({ ...failed, node_order: ["cp"] }, single), /invalid/)
})
test("graph changes cancel previous requests and late responses cannot overwrite the current plan", async (t) => {
  const calls = []
  const analyzer = new TopologyAnalysis({ debounceMs: 0, request: (graph, options) => {
    const pending = deferred(); calls.push({ graph, options, ...pending }); return pending.promise
  } })
  t.after(analyzer.dispose)
  analyzer.update(single); await tick()
  const next = structuredClone(single); next.nodes[1].ip = "10.0.0.99"
  analyzer.update(next)
  assert.equal(calls[0].options.signal.aborted, true)
  assert.equal(analyzer.getSnapshot().result, null)
  await tick()
  calls[0].resolve(singleResult); await tick()
  assert.equal(analyzer.getSnapshot().pending, true)
  calls[1].resolve(singleResult); await tick()
  assert.equal(analyzer.getSnapshot().pending, false)
  assert.equal(analyzer.getSnapshot().key, JSON.stringify(next))
})
test("debouncing coalesces edits and request snapshots cannot be mutated by the caller", async (t) => {
  const calls = []
  const analyzer = new TopologyAnalysis({ debounceMs: 15, request: async (graph) => { calls.push(graph); return singleResult } })
  t.after(analyzer.dispose)
  const graph = structuredClone(single)
  analyzer.update(graph); analyzer.update(graph)
  graph.nodes[1].properties.cpu = "5"
  analyzer.update(graph)
  graph.nodes[1].properties.cpu = "999"
  await new Promise((resolve) => setTimeout(resolve, 40))
  assert.equal(calls.length, 1)
  assert.equal(calls[0].nodes[1].properties.cpu, "5")
})
test("disposed and Strict Mode requests cannot publish after unmount; restart reloads the same graph", async () => {
  const calls = []
  const analyzer = new TopologyAnalysis({ debounceMs: 0, request: () => { const pending = deferred(); calls.push(pending); return pending.promise } })
  analyzer.update(single); await tick()
  analyzer.dispose()
  calls[0].resolve(singleResult); await tick()
  assert.equal(analyzer.getSnapshot().result, null)
  analyzer.update(single); await tick()
  assert.equal(calls.length, 2)
  calls[1].resolve(singleResult); await tick()
  assert.equal(analyzer.getSnapshot().result.valid, true)
  analyzer.dispose()
})
test("analysis errors keep the request ID and retry can recover the current graph", async (t) => {
  let calls = 0
  const analyzer = new TopologyAnalysis({ debounceMs: 0, request: async () => {
    if (++calls === 1) throw new ApiError("Unavailable", 502, "upstream_unavailable", "7306d6c4-f70f-494c-85a5-1c17c684871a")
    return singleResult
  } })
  t.after(analyzer.dispose)
  analyzer.update(single); await tick()
  assert.match(analyzer.getSnapshot().error, /7306d6c4/)
  assert.equal(analyzer.getSnapshot().result, null)
  analyzer.retry(); await tick()
  assert.equal(analyzer.getSnapshot().error, null)
  assert.equal(analyzer.getSnapshot().result.valid, true)
})
test("malformed successful responses fail closed and cannot enable generation", async (t) => {
  const analyzer = new TopologyAnalysis({ debounceMs: 0, request: async () => ({ valid: true }) })
  t.after(analyzer.dispose)
  analyzer.update(single); await tick()
  assert.equal(analyzer.getSnapshot().result, null)
  assert.match(analyzer.getSnapshot().error, /invalid topology analysis/)
})
