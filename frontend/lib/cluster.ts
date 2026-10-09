import type { Node } from "@xyflow/react"
import type { NodeKind } from "./catalog"

export interface K8sNodeData extends Record<string, unknown> {
  kind: NodeKind
  label: string
  labels?: Record<string, string>
  config: Record<string, string | number>
  status: "idle" | "queued" | "provisioning" | "ready" | "error"
}
export type FlowNode = Node<K8sNodeData>
export interface ValidationIssue {
  level: "error" | "warning"
  message: string
}
