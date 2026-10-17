"use client"

import { useState } from "react"
import { FolderOpen, FilePlus2, Save, Trash2, RefreshCw, Loader2 } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { DialogBox } from "@/components/ui/dialog"
import type { Project } from "@/lib/api"
import type { ProjectWorkspace, WorkspaceSnapshot } from "@/lib/project-workspace"

type PendingAction = { kind: "new" } | { kind: "open" | "delete"; project: Project }

export function ProjectBar({ workspace, state, dirty, locked }: {
  workspace: ProjectWorkspace
  state: WorkspaceSnapshot
  dirty: boolean
  locked: boolean
}) {
  const [libraryOpen, setLibraryOpen] = useState(false)
  const [query, setQuery] = useState("")
  const [pending, setPending] = useState<PendingAction | null>(null)
  const busy = state.operation !== null || locked
  const canWrite = workspace.canWrite
  const filtered = state.projects.filter((project) => (project.name + " " + project.description).toLocaleLowerCase().includes(query.toLocaleLowerCase()))
  const openProject = async (project: Project) => {
    if (await workspace.openProject(project.id)) setLibraryOpen(false)
  }
  const requestOpen = (project: Project) => {
    if (workspace.isDirty()) setPending({ kind: "open", project })
    else void openProject(project)
  }
  const requestNew = () => {
    if (workspace.isDirty()) setPending({ kind: "new" })
    else workspace.newDraft()
  }
  const confirm = async () => {
    if (!pending || busy) return
    if (pending.kind === "new") workspace.newDraft()
    else if (pending.kind === "open") await openProject(pending.project)
    else await workspace.deleteProject(pending.project.id)
    setPending(null)
  }
  const reloading = pending?.kind === "open" && state.saveConflict && pending.project.id === state.project?.id
  const status = state.operation ? "Working…" : dirty ? "Unsaved changes" : state.notice ?? (state.project ? "Saved" : "Draft")

  return (
    <>
      <section aria-label="Project workspace" className="shrink-0 border-b border-border bg-sidebar/80 px-4 py-2">
        <div className="flex flex-wrap items-center gap-2">
          <label htmlFor="project-name" className="text-xs font-medium text-muted-foreground">Project</label>
          <Input id="project-name" aria-label="Project name" value={state.name} onChange={(event) => workspace.setName(event.target.value)}
            maxLength={255} disabled={!canWrite || busy} className="h-8 w-48" />
          <textarea aria-label="Project description" value={state.description} onChange={(event) => workspace.setDescription(event.target.value)}
            placeholder="Description" rows={1} disabled={!canWrite || busy}
            className="h-8 min-w-40 flex-1 resize-none rounded-lg border border-input bg-background px-3 py-1 text-sm outline-none focus:border-ring disabled:opacity-50" />
          <span role="status" className={"mr-2 text-xs " + (dirty ? "text-[var(--warning)]" : "text-muted-foreground")}>{status}</span>
          {state.project && <span className="text-xs text-muted-foreground">Revision {state.project.revision}</span>}
          <Button variant="outline" size="sm" onClick={requestNew} disabled={!canWrite || busy}><FilePlus2 />New</Button>
          <Button variant="outline" size="sm" onClick={() => { setLibraryOpen(true); void workspace.loadList() }} disabled={busy}><FolderOpen />Projects</Button>
          <Button size="sm" onClick={() => { void workspace.save() }} disabled={!canWrite || busy || state.saveConflict}>
            {state.operation === "save" ? <Loader2 className="animate-spin" /> : <Save />}
            {state.project ? "Save project" : "Create project"}
          </Button>
          <Button variant="destructive" size="icon-sm" aria-label="Delete current project" disabled={!canWrite || !state.project || busy}
            onClick={() => { if (state.project) setPending({ kind: "delete", project: state.project }) }}><Trash2 /></Button>
        </div>
        {!canWrite && <p className="mt-1 text-xs text-muted-foreground">Read-only access. An editor or administrator can create, save and delete projects.</p>}
        {state.saveConflict ? <div role="alert" className="mt-2 rounded-lg border border-border p-3 text-sm">
          <p>{state.error ?? "The project changed on the server."}</p>
          <p className="mt-1">Your local changes are still in the editor. Open the latest server version or save a separate copy.</p>
          <div className="mt-2 flex flex-wrap gap-2">
            <Button variant="outline" size="sm" disabled={busy || !state.project}
              onClick={() => { if (state.project) setPending({ kind: "open", project: state.project }) }}>Open server version</Button>
            <Button size="sm" disabled={!canWrite || busy} onClick={() => { void workspace.saveCopy() }}>Save as copy</Button>
          </div>
        </div> : state.error && <p role="alert" className="mt-2 break-words text-sm text-destructive">{state.error}</p>}
      </section>

      <DialogBox open={libraryOpen} onOpenChange={setLibraryOpen} dismissible={!busy} title="Your projects"
        description="Open a saved graph or manage your projects.">
        <div className="mb-4 flex gap-2">
          <Input aria-label="Search projects" placeholder="Search projects" value={query} onChange={(event) => setQuery(event.target.value)} />
          <Button variant="outline" aria-label="Refresh projects" disabled={busy} onClick={() => { void workspace.loadList() }}><RefreshCw /></Button>
        </div>
        {state.error && <p role="alert" className="mb-3 text-sm text-destructive">{state.error}</p>}
        {state.operation === "list" ? <p role="status" className="py-8 text-center text-muted-foreground">Loading projects…</p> : (
          <ul className="max-h-[50vh] space-y-2 overflow-y-auto">
            {filtered.map((project) => (
              <li key={project.id} className="flex items-center gap-3 rounded-lg border border-border p-3">
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm font-medium">{project.name}{state.project?.id === project.id ? " · current" : ""}</p>
                  <p className="truncate text-xs text-muted-foreground">{project.description || "No description"}</p>
                  <p className="mt-1 text-[11px] text-muted-foreground">Updated {new Date(project.updated_at).toLocaleString()}</p>
                </div>
                <Button variant="outline" size="sm" disabled={busy} onClick={() => requestOpen(project)}>Open</Button>
                <Button variant="destructive" size="icon-sm" aria-label={"Delete " + project.name} disabled={!canWrite || busy}
                  onClick={() => setPending({ kind: "delete", project })}><Trash2 /></Button>
              </li>
            ))}
            {filtered.length === 0 && <li className="py-8 text-center text-sm text-muted-foreground">{query ? "No matching projects." : "No saved projects yet."}</li>}
          </ul>
        )}
      </DialogBox>

      <DialogBox open={pending !== null} onOpenChange={(open) => { if (!open) setPending(null) }} dismissible={!busy}
        title={pending?.kind === "delete" ? "Delete project?" : reloading ? "Open server version?" : "Discard unsaved changes?"}
        description={pending?.kind === "delete"
          ? 'Delete "' + pending.project.name + '" and its saved graph? This cannot be undone.' + (pending.project.id === state.project?.id && dirty ? " Your unsaved changes will also be discarded." : "")
          : reloading ? "Opening the server version will discard your local changes. Cancel and save a copy first if you want to keep them."
          : "Your current changes have not been saved. Save the project first if you want to keep them."}>
        {state.error && <p role="alert" className="mb-3 text-sm text-destructive">{state.error}</p>}
        <div className="flex justify-end gap-2">
          <Button variant="outline" disabled={busy} onClick={() => setPending(null)}>Cancel</Button>
          <Button variant={pending?.kind === "delete" ? "destructive" : "default"} disabled={busy} onClick={() => { void confirm() }}>
            {busy && <Loader2 className="animate-spin" />}{pending?.kind === "delete" ? "Delete project" : "Discard and continue"}
          </Button>
        </div>
      </DialogBox>
    </>
  )
}
