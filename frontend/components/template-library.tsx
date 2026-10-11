"use client"
import { useState } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { DialogBox } from "@/components/ui/dialog"
import type { ProjectWorkspace } from "@/lib/project-workspace"
import { serializeProjectGraph } from "@/lib/project-graph"
import { listTemplates, getTemplate, saveTemplate, deleteTemplate, type SavedTemplate } from "@/lib/templates"

export function TemplateLibrary({ workspace, locked }: { workspace: ProjectWorkspace; locked: boolean }) {
  const [open, setOpen] = useState(false)
  const [items, setItems] = useState<SavedTemplate[]>([])
  const [name, setName] = useState("")
  const [busy, setBusy] = useState(false)
  const [pending, setPending] = useState<SavedTemplate | null>(null)
  const [error, setError] = useState<string | null>(null)
  const failure = (value: unknown) => setError(value instanceof Error ? value.message : "Template operation failed")
  const refresh = async () => setItems(await listTemplates())
  const run = async (operation: () => Promise<void>) => {
    if (busy) return
    setBusy(true); setError(null)
    try { await operation() } catch (value) { failure(value) } finally { setBusy(false) }
  }
  const save = (previous?: SavedTemplate) => run(async () => {
    const state = workspace.getSnapshot()
    await saveTemplate({ name: previous?.name ?? name.trim(), description: state.description,
      topology: serializeProjectGraph(state.nodes, state.edges, workspace.getViewport()),
      ...(previous ? { expected_revision: previous.revision } : {}) }, previous?.id)
    await refresh()
  })
  const apply = (template: SavedTemplate) => {
    try { workspace.loadTemplate(template); setPending(null); setOpen(false) } catch (value) { failure(value) }
  }
  return <>
    <Button size="sm" variant="ghost" disabled={locked} onClick={() => {
      setName(workspace.getSnapshot().name); setOpen(true); void run(refresh)
    }}>Templates</Button>
    <DialogBox open={open} onOpenChange={setOpen} title="Saved templates" description="Reusable server snapshots of the graph and its settings.">
      <div className="flex flex-col gap-3">
        <Input aria-label="Template name" value={name} onChange={(event) => setName(event.target.value)} maxLength={255} />
        <Button disabled={busy || !name.trim() || !workspace.canManagePersonalTemplates} onClick={() => void save()}>Save current graph as template</Button>
        <div className="max-h-80 space-y-2 overflow-auto">{items.map((template) => <div key={template.id} className="rounded border border-border p-2 text-sm">
          <p>{template.name} · revision {template.revision}</p>
          <div className="mt-2 flex gap-1">
            <Button size="sm" variant="outline" disabled={busy} onClick={() => void run(async () => {
              const current = await getTemplate(template.id)
              if (workspace.isDirty()) setPending(current); else apply(current)
            })}>Load template</Button>
            <Button size="sm" variant="outline" disabled={busy || !workspace.canManagePersonalTemplates} onClick={() => void save(template)}>Update from current graph</Button>
            <Button size="sm" variant="destructive" disabled={busy || !workspace.canManagePersonalTemplates} onClick={() => void run(async () => { await deleteTemplate(template.id); await refresh() })}>Delete template</Button>
          </div>
        </div>)}</div>
        {pending && <div role="alert" className="rounded border border-border p-2">
          <p className="text-sm">Replace the unsaved graph with {pending.name}? The template opens as a new draft.</p>
          <Button size="sm" onClick={() => apply(pending)}>Replace current graph</Button>
          <Button size="sm" variant="ghost" onClick={() => setPending(null)}>Keep current graph</Button>
        </div>}
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      </div>
    </DialogBox>
  </>
}
