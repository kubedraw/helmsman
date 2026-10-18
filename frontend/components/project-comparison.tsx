"use client"

import { useState } from "react"
import { useCatalog } from "@/components/catalog-provider"
import { compareRevisionWithDraft, type FieldChange, type ElementChange } from "@/lib/project-comparison"
import type { ProjectRevision } from "@/lib/api"
import type { ProjectWorkspace, WorkspaceSnapshot } from "@/lib/project-workspace"

const show=(value:string|undefined)=>value===undefined ? "Not set" : value==="" ? "(empty)" : value
function FieldList({items}:{items:FieldChange[]}) {
  return <dl className="mt-2 space-y-2 text-xs">
    {items.map(item=><div key={item.field} className="rounded border border-border p-2">
      <dt className="font-medium">{item.field}</dt>
      <dd className="mt-1 whitespace-pre-wrap break-words"><span className="font-medium">Before: </span>{show(item.before)}</dd>
      <dd className="mt-1 whitespace-pre-wrap break-words"><span className="font-medium">After: </span>{show(item.after)}</dd>
    </div>)}
  </dl>
}
function Elements({title,items}:{title:string;items:ElementChange[]}) {
  if (!items.length) return null
  return <section aria-label={title} className="mt-3">
    <h4 className="font-medium">{title} ({items.length})</h4>
    <ul className="mt-2 space-y-2">
      {items.map(item=><li key={item.id}>
        <details className="rounded border border-border p-2">
          <summary className="cursor-pointer break-words">{item.kind === "added" ? "Added" : item.kind === "removed" ? "Removed" : "Changed"}: {item.label} · {item.id}</summary>
          <FieldList items={item.fields}/>
        </details>
      </li>)}
    </ul>
  </section>
}
export function ProjectComparison({revision,state,workspace}:{revision:ProjectRevision;state:WorkspaceSnapshot;workspace:ProjectWorkspace}) {
  const {byKind}=useCatalog()
  const [includeLayout,setIncludeLayout]=useState(false)
  let result:ReturnType<typeof compareRevisionWithDraft>
  try {result=compareRevisionWithDraft(revision,state,byKind,workspace.getViewport(),includeLayout)}
  catch {return <p role="alert" className="mt-3 text-destructive">This revision cannot be compared. Your draft has been kept.</p>}
  return <section aria-label="Revision comparison" className="mt-4 border-t border-border pt-3">
    <h3 className="font-medium">Changes from revision {revision.revision} to current draft</h3>
    <p className="mt-1 text-xs text-muted-foreground">The local editor is based on revision {state.project?.revision}. Unsaved changes are included.</p>
    <label className="mt-2 flex items-center gap-2 text-xs">
      <input type="checkbox" checked={includeLayout} onChange={event=>setIncludeLayout(event.target.checked)}/>
      Include layout changes
    </label>
    {result.empty ? <p className="mt-3 text-sm">No differences{includeLayout ? "." : " excluding layout."}</p> : <div className="mt-3 max-h-72 overflow-auto pr-2">
      {result.metadata.length>0 && <section aria-label="Metadata changes"><h4 className="font-medium">Project details</h4><FieldList items={result.metadata}/></section>}
      <Elements title="Node changes" items={result.nodes}/>
      <Elements title="Link changes" items={result.edges}/>
      {result.layout.length>0 && <section aria-label="Camera changes" className="mt-3"><h4 className="font-medium">Camera</h4><FieldList items={result.layout}/></section>}
    </div>}
  </section>
}
