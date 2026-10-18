"use client"
import { useEffect, useRef, useState } from "react"
import { Button } from "@/components/ui/button"
import { DialogBox } from "@/components/ui/dialog"
import { ApiError } from "@/lib/http"
import { listProjectBundles,createProjectBundle,deleteProjectBundle,downloadProjectBundle,type ProjectBundle } from "@/lib/project-bundles"
import type { Project } from "@/lib/api"

export function ProjectBundles({project,canWrite,dirty,locked}:{project:Project|null;canWrite:boolean;dirty:boolean;locked:boolean}) {
  const [open,setOpen]=useState(false)
  const [items,setItems]=useState<ProjectBundle[]>([])
  const [busy,setBusy]=useState(false)
  const [error,setError]=useState<string|null>(null)
  const [notice,setNotice]=useState<string|null>(null)
  const [deleting,setDeleting]=useState<ProjectBundle|null>(null)
  const request=useRef<AbortController|null>(null)
  const pending=useRef(false)
  useEffect(()=>()=>{request.current?.abort()},[])
  const run=async(action:(signal:AbortSignal,current:()=>boolean)=>Promise<void>)=>{
    if(pending.current)return
    const controller=new AbortController();request.current=controller;pending.current=true
    const current=()=>!controller.signal.aborted && request.current===controller
    setBusy(true);setError(null);setNotice(null)
    try {await action(controller.signal,current)}
    catch(failure){if(current())setError(failure instanceof ApiError ? failure.message+(failure.requestId?" (Request: "+failure.requestId+")":"")+(failure.details.length?" · "+failure.details.map(item=>item.field+": "+item.message).join("; "):"") : failure instanceof Error ? failure.message : "Package request failed.")}
    finally {if(current()){pending.current=false;setBusy(false);request.current=null}}
  }
  const refresh=()=>run(async(signal,current)=>{
    if(!project)return
    const value=await listProjectBundles(project.id,signal)
    if(current())setItems(value)
  })
  const create=()=>run(async(signal,current)=>{
    if(!project || !canWrite || dirty || locked)return
    const value=await createProjectBundle(project.id,project.revision,signal)
    if(current()){setItems(previous=>[value,...previous.filter(item=>item.id!==value.id)]);setNotice("Package saved for revision "+value.revision+". No commands were executed.")}
  })
  return <>
    <Button variant="outline" size="sm" disabled={!project || locked} onClick={()=>{setOpen(true);void refresh()}}>Packages</Button>
    <DialogBox open={open} onOpenChange={setOpen} dismissible={!busy} title="Saved packages"
      description="Archives are saved from an exact project revision. Downloads return the stored bytes.">
      <div className="flex flex-wrap gap-2">
        <Button variant="outline" size="sm" disabled={busy} onClick={()=>void refresh()}>Refresh packages</Button>
        <Button size="sm" disabled={busy || locked || dirty || !canWrite || items.length>=50}
          onClick={()=>void create()}>Create from saved revision {project?.revision}</Button>
      </div>
      {dirty && <p className="mt-2 text-sm">Save your project changes before creating a package.</p>}
      {!canWrite && <p className="mt-2 text-sm">Read-only access. You can download saved packages.</p>}
      {items.length>=50 && <p className="mt-2 text-sm">This project has 50 packages. Delete an unneeded package before creating another.</p>}
      {busy && <p role="status" className="mt-2 text-sm">Working…</p>}
      {notice && <p role="status" className="mt-2 text-sm">{notice}</p>}
      {error && <p role="alert" className="mt-2 break-words text-sm text-destructive">{error}</p>}
      <ul className="mt-3 max-h-[50vh] space-y-3 overflow-auto">
        {items.map(item=><li key={item.id} className="rounded-lg border border-border p-3 text-sm">
          <p className="font-medium">Revision {item.revision} · {item.project_name}</p>
          <p>{new Date(item.created_at).toLocaleString()} · {item.file_count} files · {Math.ceil(item.size/1024)} KiB</p>
          <p className="break-all text-xs text-muted-foreground">Catalog {item.catalog_revision} · SHA-256 {item.sha256}</p>
          <div className="mt-2 flex gap-2">
            <Button variant="outline" size="sm" disabled={busy} aria-label={"Download package "+item.id}
              onClick={()=>void run(async(signal,current)=>{
                const blob=await downloadProjectBundle(item,signal)
                if(!current())return
                const url=URL.createObjectURL(blob)
                const anchor=document.createElement("a");anchor.href=url;anchor.download=item.id+".tar";anchor.click()
                setTimeout(()=>URL.revokeObjectURL(url),1000)
              })}>Download TAR</Button>
            <Button variant="destructive" size="sm" disabled={busy || !canWrite || locked}
              aria-label={"Delete package "+item.id} onClick={()=>setDeleting(item)}>Delete</Button>
          </div>
        </li>)}
        {!busy && items.length===0 && <li>No saved packages.</li>}
      </ul>
    </DialogBox>
    <DialogBox open={deleting!==null} onOpenChange={value=>{if(!value)setDeleting(null)}} dismissible={!busy}
      title="Delete saved package?" description={"Delete the archive for revision "+deleting?.revision+"?"}>
      {error && <p role="alert" className="mb-3 text-sm text-destructive">{error}</p>}
      <div className="flex justify-end gap-2">
        <Button variant="outline" disabled={busy} onClick={()=>setDeleting(null)}>Cancel</Button>
        <Button variant="destructive" disabled={busy || !canWrite || locked} onClick={()=>void run(async(signal,current)=>{
          if(!deleting)return
          await deleteProjectBundle(deleting.id,signal)
          if(current()){setItems(previous=>previous.filter(item=>item.id!==deleting.id));setDeleting(null);setNotice("Package deleted.")}
        })}>Delete package</Button>
      </div>
    </DialogBox>
  </>
}
