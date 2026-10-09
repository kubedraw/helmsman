import { readFileSync } from "node:fs"
const read = (name) => JSON.parse(readFileSync(new URL("../../backend/shared/topology/testdata/" + name + ".json", import.meta.url), "utf8"))
const single = read("single"), singleResult = read("single-analysis")
const ha = read("ha-template"), haResult = read("ha-template-analysis")

export function failedAnalysis(result, errors) {
  return { ...result, valid: false, errors, node_order: [], stages: [], dependencies: [], ha: { ...result.ha, resilient: false } }
}
export function analysisResponse(graph) {
  for (const [fixture, result] of [[single, singleResult], [ha, haResult]]) {
    if (graph.nodes.length === fixture.nodes.length && graph.nodes.every((node, index) => node.type === fixture.nodes[index].type)) {
      const ids = new Map(fixture.nodes.map((node, index) => [node.id, graph.nodes[index].id]))
      const translate = (value) => {
        if (typeof value === "string") return ids.get(value) ?? value
        if (Array.isArray(value)) return value.map(translate)
        if (value && typeof value === "object") return Object.fromEntries(Object.entries(value).map(([key, entry]) => [key, translate(entry)]))
        return value
      }
      return translate(structuredClone(result))
    }
  }
  const cp = graph.nodes.filter((node) => node.type === "control-plane")
  const result = {
    valid: true, errors: [], warnings: [], node_order: graph.nodes.map((node) => node.id),
    stages: [{ index: 0, node_ids: graph.nodes.map((node) => node.id) }],
    dependencies: graph.nodes.map((node) => ({ node_id: node.id, depends_on: [] })),
    bootstrap_node_id: cp[0]?.id ?? "", api_endpoint: "10.0.0.10:6443",
    ha: { enabled: cp.length > 1, mode: "stacked", resilient: false, control_planes: cp.length, etcd_members: cp.length, quorum: cp.length ? Math.floor(cp.length / 2) + 1 : 0, failure_tolerance: 0, load_balancer_replicas: 0 },
  }
  return cp.length ? result : failedAnalysis(result, [{ field: "nodes", message: "At least one control-plane is required." }])
}
