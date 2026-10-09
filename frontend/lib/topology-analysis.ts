import { analyzeTopology, type AnalyzeResponse, type BackendTopology } from "./api.ts"
import { ApiError } from "./http.ts"

export interface AnalysisState {
  key: string
  pending: boolean
  result: AnalyzeResponse | null
  error: string | null
}
type Request = (graph: BackendTopology, options?: Pick<RequestInit, "signal">) => Promise<AnalyzeResponse>

// Validate plan integrity, without duplicating the server's topology rules.
export function verifyAnalysis(result: AnalyzeResponse, graph: BackendTopology): AnalyzeResponse {
  const invalid = () => new Error("The server returned an invalid topology analysis.")
  if (!result || typeof result.valid !== "boolean" || !result.ha ||
      !Array.isArray(result.errors) || !Array.isArray(result.warnings) || !Array.isArray(result.node_order) ||
      !Array.isArray(result.stages) || !Array.isArray(result.dependencies) ||
      [...result.errors, ...result.warnings].some((issue) => typeof issue.field !== "string" || typeof issue.message !== "string")) throw invalid()
  if (typeof result.ha.enabled !== "boolean" || typeof result.ha.resilient !== "boolean" ||
      !["stacked", "external"].includes(result.ha.mode) ||
      [result.ha.control_planes, result.ha.etcd_members, result.ha.quorum, result.ha.failure_tolerance, result.ha.load_balancer_replicas]
        .some((value) => !Number.isInteger(value) || value < 0)) throw invalid()
  if (!result.valid) {
    if (result.errors.length === 0 || result.node_order.length || result.stages.length || result.dependencies.length) throw invalid()
    return result
  }
  const ids = new Set(graph.nodes.map((node) => node.id))
  if (result.errors.length || result.node_order.length !== ids.size || new Set(result.node_order).size !== ids.size ||
      result.node_order.some((id) => !ids.has(id)) ||
      !graph.nodes.some((node) => node.id === result.bootstrap_node_id && node.type === "control-plane")) throw invalid()
  const stages = new Map<string, number>()
  const flattened: string[] = []
  result.stages.forEach((stage, index) => {
    if (stage.index !== index || !Array.isArray(stage.node_ids) || stage.node_ids.length === 0) throw invalid()
    for (const id of stage.node_ids) { stages.set(id, index); flattened.push(id) }
  })
  if (JSON.stringify(flattened) !== JSON.stringify(result.node_order) ||
      result.dependencies.length !== ids.size ||
      new Set(result.dependencies.map((entry) => entry.node_id)).size !== ids.size) throw invalid()
  for (const entry of result.dependencies) {
    if (!ids.has(entry.node_id) || !Array.isArray(entry.depends_on) || new Set(entry.depends_on).size !== entry.depends_on.length ||
        entry.depends_on.some((id) => !ids.has(id) || stages.get(id)! >= stages.get(entry.node_id)!)) throw invalid()
  }
  return result
}

export class TopologyAnalysis {
  private state: AnalysisState = { key: "", pending: true, result: null, error: null }
  private listeners = new Set<() => void>()
  private graph: BackendTopology | null = null
  private revision = 0
  private disposed = false
  private timer: ReturnType<typeof setTimeout> | null = null
  private controller: AbortController | null = null
  private request: Request
  private debounceMs: number

  constructor(options: { request?: Request; debounceMs?: number } = {}) {
    this.request = options.request ?? analyzeTopology
    this.debounceMs = options.debounceMs ?? 250
  }
  getSnapshot = () => this.state
  subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => { this.listeners.delete(listener) }
  }
  private publish(next: AnalysisState) {
    this.state = next
    for (const listener of this.listeners) listener()
  }
  update(graph: BackendTopology, force = false) {
    const key = JSON.stringify(graph)
    if (!force && !this.disposed && key === this.state.key) return
    this.disposed = false
    this.controller?.abort()
    if (this.timer !== null) clearTimeout(this.timer)
    const revision = ++this.revision
    const controller = new AbortController()
    this.controller = controller
    this.graph = JSON.parse(key) as BackendTopology
    const snapshot = this.graph
    this.publish({ key, pending: true, result: null, error: null })
    this.timer = setTimeout(() => {
      this.timer = null
      Promise.resolve().then(() => this.request(snapshot, { signal: controller.signal })).then((result) => {
        if (!this.disposed && revision === this.revision && !controller.signal.aborted) {
          this.publish({ key, pending: false, result: verifyAnalysis(result, snapshot), error: null })
        }
      }).catch((failure: unknown) => {
        if (this.disposed || revision !== this.revision || controller.signal.aborted) return
        let message = failure instanceof Error ? failure.message : "Topology analysis failed."
        if (failure instanceof ApiError && failure.requestId) message += " (Request: " + failure.requestId + ")"
        this.publish({ key, pending: false, result: null, error: message })
      })
    }, this.debounceMs)
  }
  retry = () => { if (this.graph) this.update(this.graph, true) }
  dispose = () => {
    this.disposed = true
    this.revision++
    this.controller?.abort()
    if (this.timer !== null) clearTimeout(this.timer)
    this.timer = null
  }
}
