"use client"

import type { AnalyzeResponse, BackendTopology } from "@/lib/api"
import type { FlowNode } from "@/lib/cluster"
import { Button } from "@/components/ui/button"
import { ScrollArea } from "@/components/ui/scroll-area"
import { ListChecks, X, Loader2 } from "lucide-react"

export function issueNode(field: string, graph: BackendTopology): string | null {
  const node = /^nodes\[(\d+)\]/.exec(field)
  if (node) return graph.nodes[Number(node[1])]?.id ?? null
  const edge = /^edges\[(\d+)\]/.exec(field)
  if (edge) return graph.edges[Number(edge[1])]?.source ?? null
  return null
}
function nodeLabel(node: FlowNode | undefined, fallback: string) {
  if (!node) return fallback
  return node.data.config.hostname ? node.data.label + " · " + node.data.config.hostname : node.data.label
}
export function ApplicationPlan({ result, nodes, onSelect }: { result: AnalyzeResponse; nodes: FlowNode[]; onSelect: (id: string) => void }) {
  const byId = new Map(nodes.map((node) => [node.id, node]))
  const dependencies = new Map(result.dependencies.map((entry) => [entry.node_id, entry.depends_on]))
  if (!result.valid) return <p className="p-3 text-sm text-muted-foreground">Resolve the errors to build an application plan.</p>
  return (
    <ol aria-label="Application stages" className="flex flex-col gap-3 p-3">
      {result.stages.map((stage) => (
        <li key={stage.index} className="rounded-lg border border-border p-3">
          <p className="mb-2 text-xs font-semibold">Stage {stage.index + 1}{stage.node_ids.length > 1 ? " · parallel" : ""}</p>
          <div className="flex flex-col gap-2">
            {stage.node_ids.map((id) => (
              <div key={id}>
                <button onClick={() => onSelect(id)} className="text-left text-xs text-primary hover:underline">{nodeLabel(byId.get(id), id)}</button>
                <p className="break-words text-[11px] text-muted-foreground">
                  {(dependencies.get(id)?.length ?? 0) > 0 ? "After: " + dependencies.get(id)!.map((dependency) => nodeLabel(byId.get(dependency), dependency)).join(", ") : "No application prerequisites"}
                </p>
              </div>
            ))}
          </div>
        </li>
      ))}
    </ol>
  )
}
interface Props {
  open: boolean
  pending: boolean
  error: string | null
  result: AnalyzeResponse | null
  graph: BackendTopology
  nodes: FlowNode[]
  onSelect: (id: string) => void
  onRetry: () => void
  onClose: () => void
}
export function TopologyAnalysisPanel({ open, pending, error, result, graph, nodes, onSelect, onRetry, onClose }: Props) {
  if (!open) return null
  return (
    <section aria-label="Topology analysis" className="flex h-[320px] shrink-0 flex-col border-t border-border bg-card">
      <div className="flex items-center justify-between border-b border-border px-3 py-2">
        <p className="flex items-center gap-2 text-sm font-semibold"><ListChecks className="size-4" />Topology analysis</p>
        <Button variant="ghost" size="icon-sm" onClick={onClose} aria-label="Close analysis"><X className="size-4" /></Button>
      </div>
      {pending ? <p role="status" className="flex items-center gap-2 p-4 text-sm"><Loader2 className="size-4 animate-spin" />Analyzing topology…</p> : error ? (
        <div className="p-4"><p role="alert" className="mb-3 text-sm text-destructive">{error}</p><Button size="sm" onClick={onRetry}>Retry analysis</Button></div>
      ) : result ? (
        <div className="grid min-h-0 flex-1 grid-cols-2 divide-x divide-border">
          <ScrollArea className="min-h-0">
            <div className="space-y-3 p-3">
              <div className="rounded-lg border border-border p-3 text-xs">
                <p className="font-semibold">{result.ha.enabled ? result.ha.resilient ? "HA topology ready" : "HA requires fixes" : result.ha.control_planes === 1 ? "Single control-plane topology" : "Incomplete cluster topology"}</p>
                <p className="mt-1 text-muted-foreground">{result.ha.mode === "external" ? "External etcd" : "Stacked etcd"} · {result.ha.etcd_members} members · quorum {result.ha.quorum} · tolerates {result.ha.failure_tolerance} member failures</p>
                <p className="mt-1 break-all font-mono text-muted-foreground">API: {result.api_endpoint || "Unavailable"}</p>
              </div>
              {result.errors.length === 0 && <p className="text-xs text-[var(--success)]">Graph, network and dependency checks passed.</p>}
              {[...result.errors.map((issue) => ({ ...issue, tone: "error" })), ...result.warnings.map((issue) => ({ ...issue, tone: "warning" }))].map((issue, index) => {
                const id = issueNode(issue.field, graph)
                const label = id ? nodeLabel(nodes.find((node) => node.id === id), id) : "Cluster"
                const color = issue.tone === "error" ? "text-destructive" : "text-[var(--warning)]"
                return <div key={issue.field + issue.message + index} className={"text-xs " + color}>
                  {id ? <button onClick={() => onSelect(id)} className="mb-1 text-left font-medium hover:underline">{label}</button> : <p className="mb-1 font-medium">{label}</p>}
                  <p>{issue.message}</p>
                </div>
              })}
            </div>
          </ScrollArea>
          <ScrollArea className="min-h-0"><ApplicationPlan result={result} nodes={nodes} onSelect={onSelect} /></ScrollArea>
        </div>
      ) : null}
    </section>
  )
}
