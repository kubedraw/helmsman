import { NodeChangeset, EdgeChangeset, type Edge } from "@xyflow/react"
import type { FlowNode } from "./cluster"

export function applyGraphNodeChanges(changes: NodeChangeset<FlowNode>, nodes: FlowNode[], canEdit: boolean): FlowNode[] {
  if (canEdit) return changes.applyTo(nodes)
  const allowed = new NodeChangeset<FlowNode>([...changes].filter(change => change.type === "select" || change.type === "dimensions"))
  return allowed.applyTo(nodes)
}

export function applyGraphEdgeChanges(changes: EdgeChangeset<Edge>, edges: Edge[], canEdit: boolean): Edge[] {
  if (canEdit) return changes.applyTo(edges)
  const allowed = new EdgeChangeset<Edge>([...changes].filter(change => change.type === "select"))
  return allowed.applyTo(edges)
}
