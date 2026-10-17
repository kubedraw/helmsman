import { sessionRevision } from "./session-state.ts"
import type { components } from "./api.generated"
import { clearSession } from "./auth.ts"
import { requestJSON, API_BASE, ApiError } from "./http.ts"

export type Job = components["schemas"]["Job"]
export type JobTask = components["schemas"]["JobTask"]
export const executionCapabilities = (signal?: AbortSignal) => requestJSON<components["schemas"]["ExecutionCapabilities"]>("/api/v1/execution/capabilities", { ...auth(), signal })
export const listJobTasks = (id: string, signal?: AbortSignal) => requestJSON<components["schemas"]["JobTaskList"]>("/api/v1/jobs/{id}/tasks", { ...auth(), signal, pathParams: { id } })
export type JobEvent = components["schemas"]["JobEvent"]
export type JobResult = components["schemas"]["JobResult"]
export type RunArtifact = components["schemas"]["RunArtifact"]
export const terminalJob = (status: string) => ["succeeded", "failed", "cancelled", "interrupted"].includes(status)
const auth = () => ({ onUnauthorized: clearSession })
export const listJobs = (signal?: AbortSignal) => requestJSON<Job[]>("/api/v1/jobs", { ...auth(), signal })
export const getJob = (id: string, signal?: AbortSignal) => requestJSON<Job>("/api/v1/jobs/{id}", { ...auth(), signal, pathParams: { id } })
export const cancelJob = (id: string) => requestJSON<Job>("/api/v1/jobs/{id}/cancel", { ...auth(), method: "POST", pathParams: { id } })
export const getJobResult = (id: string, signal?: AbortSignal) => requestJSON<JobResult>("/api/v1/jobs/{id}/result", { ...auth(), signal, pathParams: { id } })
export const listRunArtifacts = (id: string, signal?: AbortSignal) => requestJSON<RunArtifact[]>("/api/v1/jobs/{id}/artifacts", { ...auth(), signal, pathParams: { id } })
export const createJob = (projectId: string, revision: number, mode: "simulation" | "execution" = "simulation") =>
  requestJSON<Job>("/api/v1/jobs", { ...auth(), method: "POST", body: JSON.stringify({ project_id: projectId, graph_revision: revision, mode, ...(mode === "execution" ? { timeout_seconds: 7200 } : {}) }) })

async function checkedFetch(url: string, signal?: AbortSignal) {
  const revision = sessionRevision()
  const response = await fetch(url, { credentials:"same-origin",cache:"no-store", signal })
  if (response.status === 401 && revision === sessionRevision()) clearSession()
  if (!response.ok) throw new ApiError("Run request failed (HTTP " + response.status + ")", response.status, "http_error", response.headers.get("X-Request-ID"))
  return response
}
/** Parse incrementally: TCP chunks are unrelated to SSE records or UTF-8 characters. */
export async function readJobEvents(response: Response, after: number, onEvent: (event: JobEvent) => void) {
  if (!response.body) throw new Error("The event stream has no body")
  const reader = response.body.getReader()
  const decoder = new TextDecoder()
  let buffer = ""
  const process = () => {
    let end: number
    while ((end = buffer.indexOf("\n\n")) >= 0) {
      const frame = buffer.slice(0, end); buffer = buffer.slice(end + 2)
      const data = frame.split("\n").filter((line) => line.startsWith("data:")).map((line) => line.slice(5).trimStart()).join("\n")
      if (!data) continue
      const event = JSON.parse(data) as JobEvent
      if (!Number.isSafeInteger(event.sequence) || event.sequence < 1 || typeof event.message !== "string" ||
          typeof event.kind !== "string" || typeof event.status !== "string" || typeof event.step_id !== "string")
        throw new Error("Invalid job event")
      if (event.sequence <= after) continue
      if (event.sequence !== after + 1) throw new Error("Job event sequence has a gap")
      onEvent(event); after = event.sequence
    }
  }
  try {
    for (;;) {
      const { value, done } = await reader.read()
      buffer = (buffer + decoder.decode(value, { stream: !done })).replace(/\r\n/g, "\n")
      if (buffer.length > 256 * 1024) throw new Error("Job event exceeds the size limit")
      process()
      if (done) { if (buffer.trim() && !buffer.startsWith(":")) throw new Error("Truncated job event"); return after }
    }
  } finally { await reader.cancel().catch(() => {}); reader.releaseLock() }
}
function wait(signal: AbortSignal) {
  return new Promise<void>((resolve, reject) => {
    const onAbort = () => { clearTimeout(timer); reject(signal.reason ?? new Error("Aborted")) }
    const timer = setTimeout(() => { signal.removeEventListener("abort", onAbort); resolve() }, 1000)
    if (signal.aborted) { clearTimeout(timer); reject(signal.reason); return }
    signal.addEventListener("abort", onAbort, { once: true })
  })
}
export async function followJob(id: string, signal: AbortSignal, onEvent: (event: JobEvent) => void, onStatus: (job: Job) => void) {
  let after = 0
  let statusVersion = 0
  for (;;) {
    if (signal.aborted) throw signal.reason
    try {
      const response = await checkedFetch(API_BASE + "/jobs/" + encodeURIComponent(id) + "/events?after=" + after, signal)
      after = await readJobEvents(response, after, (event) => {
        onEvent(event); after = event.sequence
        if (event.kind === "status" || event.kind === "phase") {
          const version = ++statusVersion
          void getJob(id, signal).then((job) => { if (!signal.aborted && version === statusVersion) onStatus(job) }).catch(() => {})
        }
      })
      ++statusVersion
      const job = await getJob(id, signal); onStatus(job)
      if (terminalJob(job.status)) return job
    } catch (error) {
      if (signal.aborted || error instanceof ApiError) throw error
      // A network interruption resumes from the last persisted sequence.
      ++statusVersion
      const job = await getJob(id, signal); onStatus(job)
      if (terminalJob(job.status)) {
        // Fetch once more to replay terminal events that arrived during the interruption.
        const response = await checkedFetch(API_BASE + "/jobs/" + encodeURIComponent(id) + "/events?after=" + after, signal)
        await readJobEvents(response, after, (event) => { onEvent(event); after = event.sequence }); return job
      }
    }
    await wait(signal)
  }
}
export async function downloadRunFile(id: string, kind: "artifact" | "logs", name: string) {
  const path = kind === "artifact" ? "/artifacts/" + encodeURIComponent(id) + "/download" : "/jobs/" + encodeURIComponent(id) + "/logs"
  const response = await checkedFetch(API_BASE + path)
  const url = URL.createObjectURL(await response.blob())
  const anchor = document.createElement("a"); anchor.href = url; anchor.download = name; anchor.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
