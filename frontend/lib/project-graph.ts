import { MarkerType, type Edge, type Viewport } from "@xyflow/react"
import { CATALOG_BY_KIND, ACCENT_VAR } from "./catalog.ts"
import type { FlowNode } from "./cluster"
import { toBackendTopology, type BackendTopology } from "./api.ts"

const invalidGraph = () => new Error("The saved graph is invalid and cannot be opened.")
const finitePoint = (point: { x: number; y: number }) =>
  Number.isFinite(point.x) && Number.isFinite(point.y) && Math.abs(point.x) <= 1_000_000 && Math.abs(point.y) <= 1_000_000

export function serializeProjectGraph(nodes: FlowNode[], edges: Edge[], viewport?: Viewport): BackendTopology {
  const topology = toBackendTopology(nodes, edges)
  topology.nodes = topology.nodes.map((node, index) => {
    if (!finitePoint(nodes[index].position)) throw invalidGraph()
    return {
      ...node,
      label: nodes[index].data.label,
      position: { ...nodes[index].position },
      ...(nodes[index].data.labels ? { labels: { ...nodes[index].data.labels } } : {}),
    }
  })
  topology.edges = topology.edges.map((edge, index) => ({
    ...edge,
    ...(edges[index].sourceHandle != null ? { source_handle: edges[index].sourceHandle } : {}),
    ...(edges[index].targetHandle != null ? { target_handle: edges[index].targetHandle } : {}),
  }))
  if (viewport) {
    if (!finitePoint(viewport) || !Number.isFinite(viewport.zoom) || viewport.zoom < 0.01 || viewport.zoom > 10) throw invalidGraph()
    topology.viewport = { ...viewport }
  }
  return topology
}

export function restoreProjectGraph(topology: BackendTopology | null | undefined): { nodes: FlowNode[]; edges: Edge[]; viewport?: Viewport } {
  if (topology == null) return { nodes: [], edges: [] }
  if (!Array.isArray(topology.nodes) || !Array.isArray(topology.edges)) throw invalidGraph()
  const ids = new Set<string>()
  const nodes: FlowNode[] = topology.nodes.map((node, index) => {
    if (!node || typeof node.id !== "string" || !node.id || ids.has(node.id) ||
        typeof node.name !== "string" || typeof node.type !== "string" || !Object.hasOwn(CATALOG_BY_KIND, node.type)) throw invalidGraph()
    if (node.labels !== undefined && (node.labels === null || typeof node.labels !== "object" ||
        Array.isArray(node.labels) || Object.values(node.labels).some((value) => typeof value !== "string"))) throw invalidGraph()
    ids.add(node.id)
    const spec = CATALOG_BY_KIND[node.type]
    const properties = node.properties ?? {}
    if (typeof properties !== "object" || Array.isArray(properties) ||
        Object.values(properties).some((value) => typeof value !== "string")) throw invalidGraph()
    const config: Record<string, string | number> = {
      ...Object.fromEntries(spec.fields.map((field) => [field.key, field.default])),
      ...properties,
    }
    for (const field of spec.fields) {
      if (field.key === "hostname" && !Object.hasOwn(properties, "hostname")) config.hostname = node.name
      if (field.key === "ip" && !Object.hasOwn(properties, "ip") && node.ip) config.ip = node.ip
      if (field.key === "vip" && !Object.hasOwn(properties, "vip") && node.ip) config.vip = node.ip
      if (field.type === "number" && Object.hasOwn(properties, field.key) &&
          properties[field.key].trim() !== "" && Number.isFinite(Number(properties[field.key]))) {
        config[field.key] = Number(properties[field.key])
      }
    }
    const position = node.position ?? { x: 80 + (index % 3) * 300, y: 80 + Math.floor(index / 3) * 180 }
    if (!finitePoint(position) || (node.label !== undefined && typeof node.label !== "string")) throw invalidGraph()
    return {
      id: node.id, type: "k8s", position: { ...position },
      data: { kind: node.type, label: node.label ?? spec.label, config, status: "idle", ...(node.labels ? { labels: { ...node.labels } } : {}) },
    }
  })
  const byId = new Map(nodes.map((node) => [node.id, node]))
  const edgeIds = new Set<string>()
  const edges: Edge[] = topology.edges.map((edge) => {
    if (!edge || typeof edge.id !== "string" || !edge.id || edgeIds.has(edge.id) ||
        !ids.has(edge.source) || !ids.has(edge.target) ||
        (edge.source_handle !== undefined && typeof edge.source_handle !== "string") ||
        (edge.target_handle !== undefined && typeof edge.target_handle !== "string")) throw invalidGraph()
    edgeIds.add(edge.id)
    const source = byId.get(edge.source)!
    const color = ACCENT_VAR[CATALOG_BY_KIND[source.data.kind].accent]
    return {
      id: edge.id, source: edge.source, target: edge.target,
      sourceHandle: edge.source_handle ?? null, targetHandle: edge.target_handle ?? null,
      type: "smoothstep", style: { stroke: color }, markerEnd: { type: MarkerType.ArrowClosed, color },
    }
  })
  if (topology.viewport && (!finitePoint(topology.viewport) || !Number.isFinite(topology.viewport.zoom) ||
      topology.viewport.zoom < 0.01 || topology.viewport.zoom > 10)) throw invalidGraph()
  return { nodes, edges, ...(topology.viewport ? { viewport: { ...topology.viewport } } : {}) }
}

function sortedMap(values: Record<string, string> | undefined) {
  return values ? Object.fromEntries(Object.entries(values).sort(([a], [b]) => a.localeCompare(b))) : undefined
}

// Selection, measurements, animation, run status and camera movement are not edits.
export function projectFingerprint(name: string, description: string, nodes: FlowNode[], edges: Edge[]) {
  const graph = serializeProjectGraph(nodes, edges)
  graph.nodes = graph.nodes.map((node) => ({ ...node, properties: sortedMap(node.properties), labels: sortedMap(node.labels) }))
  return JSON.stringify({ name: name.trim(), description, graph })
}
