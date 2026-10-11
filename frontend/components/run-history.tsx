"use client"
import { useCallback, useEffect, useRef, useState } from "react"
import { APITokens } from "@/components/api-tokens"
import { TemplateLibrary } from "@/components/template-library"
import { Button } from "@/components/ui/button"
import { DialogBox } from "@/components/ui/dialog"
import type { ProjectWorkspace } from "@/lib/project-workspace"
import { listJobs, createJob, cancelJob, followJob, getJobResult, listRunArtifacts, downloadRunFile, terminalJob, type Job, type JobEvent, type RunArtifact } from "@/lib/jobs"
import { bundleTar, verifyGeneratedBundle } from "@/lib/artifacts"
import type { BackendTopology } from "@/lib/api"

export function RunHistory({ workspace, locked }: { workspace: ProjectWorkspace; locked: boolean }) {
  const [open, setOpen] = useState(false)
  const [items, setItems] = useState<Job[]>([])
  const [selected, setSelected] = useState<Job | null>(null)
  const [events, setEvents] = useState<JobEvent[]>([])
  const [files, setFiles] = useState<RunArtifact[]>([])
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const cursor = useRef(0)
  const showError = useCallback((failure: unknown) => setError(failure instanceof Error ? failure.message : "Run request failed"), [])
  const refresh = useCallback(async () => { try { setItems(await listJobs()) } catch (failure) { showError(failure) } }, [showError])
  const selectedId = selected?.id
  useEffect(() => {
    if (!selectedId || !open) return
    const id = selectedId; const controller = new AbortController()
    // Changing selection prevents late responses from updating the next run.
    const generation = ++cursor.current
    const current = () => !controller.signal.aborted && cursor.current === generation
    void followJob(id, controller.signal,
      (event) => { if (current()) setEvents((previous) => [...previous.filter((v) => v.sequence !== event.sequence), event].slice(-1000)) },
      (job) => { if (current()) setSelected(job) },
    ).then(async () => {
      const artifacts = await listRunArtifacts(id, controller.signal)
      if (current()) { setFiles(artifacts); await refresh() }
    }).catch((failure) => { if (current()) showError(failure) })
    return () => controller.abort()
    // The stream is bound to the selected ID, not every status update.
  }, [selectedId, open, refresh, showError])
  const select = (job: Job) => { setEvents([]); setFiles([]); setError(null); setSelected(job) }
  const start = async () => {
    setBusy(true); setError(null)
    try {
      if (!await workspace.save()) throw new Error(workspace.getSnapshot().error ?? "Save the project before running")
      const project = workspace.getSnapshot().project
      if (!project?.revision) throw new Error("The server did not return a graph revision")
      const job = await createJob(project.id, project.revision)
      select(job); setOpen(true); await refresh()
    } catch (failure) { showError(failure); setOpen(true) } finally { setBusy(false) }
  }
  const bundle = async () => {
    if (!selected) return
    try {
      const result = await getJobResult(selected.id)
      const verified = await verifyGeneratedBundle(result.bundle, selected.topology as BackendTopology)
      const url = URL.createObjectURL(new Blob([bundleTar(verified.artifacts)], { type: "application/x-tar" }))
      const anchor = document.createElement("a"); anchor.href = url; anchor.download = selected.id + ".tar"; anchor.click()
      setTimeout(() => URL.revokeObjectURL(url), 1000)
    } catch (failure) { showError(failure) }
  }
  return <div className="flex items-center gap-2 border-b border-border px-3 py-1">
    <Button size="sm" variant="outline" disabled={locked || busy || !workspace.canWrite} onClick={start}>Simulate saved graph</Button>
    <Button size="sm" variant="ghost" onClick={() => { setOpen(true); void refresh() }}>Run history</Button>
    <TemplateLibrary workspace={workspace} locked={locked} />
<APITokens />
    <DialogBox open={open} onOpenChange={setOpen} title="Run history" description="Simulation verifies the installation plan. It does not install or test hosts.">
      <div className="flex max-h-[70vh] flex-col gap-3 overflow-auto">
        <Button variant="outline" size="sm" onClick={refresh}>Refresh history</Button>
        <div className="max-h-40 overflow-auto">{items.map((job) => <button key={job.id} className="block w-full rounded p-2 text-left text-xs hover:bg-secondary" onClick={() => select(job)}>
          {job.mode} · {job.status} · graph revision {job.graph_revision} · {new Date(job.created_at).toLocaleString()}
          <span className="block font-mono text-muted-foreground">{job.id}</span>
        </button>)}</div>
        {selected && <>
          <p aria-live="polite" className="text-sm">{selected.mode} · {selected.status} · {selected.result_code || "Awaiting result"}{selected.cancel_requested && !terminalJob(selected.status) ? " · cancellation requested" : ""}</p>
          <div className="flex flex-wrap gap-2">
            <Button size="sm" variant="destructive" disabled={!workspace.canWrite || terminalJob(selected.status) || selected.cancel_requested}
              onClick={() => void cancelJob(selected.id).then(setSelected).catch(showError)}>Cancel run</Button>
            <Button size="sm" variant="outline" disabled={files.length === 0} onClick={bundle}>Download run bundle</Button>
            <Button size="sm" variant="outline" onClick={() => void downloadRunFile(selected.id, "logs", selected.id + ".jsonl").catch(showError)}>Download logs</Button>
          </div>
          <pre aria-label="Run events" className="max-h-56 overflow-auto whitespace-pre-wrap rounded bg-secondary p-2 text-xs">{events.map((event) => event.sequence + " · " + event.message).join("\n")}</pre>
          {files.map((file) => <button key={file.id} className="text-left font-mono text-xs text-primary" onClick={() => void downloadRunFile(file.id, "artifact", file.path.split("/").at(-1)!).catch(showError)}>{file.path} · {file.size} bytes</button>)}
        </>}
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      </div>
    </DialogBox>
  </div>
}
