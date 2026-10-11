import { MarkerType, type Edge } from "@xyflow/react"
import { ACCENT_VAR, type CatalogByKind, type ComponentSpec } from "./catalog.ts"
import { defaultConfig } from "./catalog-settings.ts"
import type { FlowNode } from "./cluster"

export const edgeStyle = (color: string) => ({
  style: { stroke: color },
  markerEnd: { type: MarkerType.ArrowClosed, color },
})
export function buildNode(spec: ComponentSpec, position: { x: number; y: number }, id: string = crypto.randomUUID()): FlowNode {
  return {
    id, type: "k8s", position,
    data: { kind: spec.kind, label: spec.label, config: defaultConfig(spec), status: "idle" },
  }
}
export function createHATemplate(byKind: CatalogByKind, nextId: () => string = () => crypto.randomUUID()) {
  const lb = buildNode(byKind["load-balancer"], { x: 40, y: 280 }, nextId())
  lb.data.config.replicas = 2
  lb.data.config.memberIps = "10.0.0.6,10.0.0.7"
  lb.data.config.failureDomains = "zone-a,zone-b"
  const controlPlanes = ["zone-a", "zone-b", "zone-c"].map((domain, index) => {
    const node = buildNode(byKind["control-plane"], { x: 340, y: 80 + index * 200 }, nextId())
    Object.assign(node.data.config, { hostname: "cp-0" + (index + 1), ip: "10.0.0." + (10 + index), failureDomain: domain })
    return node
  })
  const workers = ["zone-a", "zone-b", "zone-c"].map((domain, index) => {
    const node = buildNode(byKind.worker, { x: 700, y: 80 + index * 200 }, nextId())
    Object.assign(node.data.config, { hostname: "worker-0" + (index + 1), ip: "10.0.0." + (20 + index), failureDomain: domain })
    return node
  })
  const cni = buildNode(byKind.cni, { x: 340, y: 680 }, nextId())
  const ingress = buildNode(byKind.ingress, { x: 1020, y: 280 }, nextId())
  const nodes = [lb, ...controlPlanes, ...workers, cni, ingress]
  const link = (source: FlowNode, target: FlowNode): Edge => ({
    id: source.id + "-" + target.id, source: source.id, target: target.id,
    ...edgeStyle(ACCENT_VAR[byKind[source.data.kind].accent]),
  })
  const edges = [
    ...controlPlanes.map((cp) => link(lb, cp)),
    ...controlPlanes.map((cp) => link(cni, cp)),
    ...controlPlanes.flatMap((cp) => workers.map((worker) => link(cp, worker))),
    link(workers[0], ingress),
  ]
  return { nodes, edges }
}
