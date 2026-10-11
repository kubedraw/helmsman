"use client"

import { useEffect, useRef, useState } from "react"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Button } from "@/components/ui/button"
import { Tabs, TabsList, TabsTrigger, TabsContent } from "@/components/ui/tabs"
import { ApplicationPlan } from "@/components/topology-analysis-panel"
import { Terminal, X, FileCode2, ListChecks, Download, Copy } from "lucide-react"
import type { AnalyzeResponse, GenerateResponse } from "@/lib/api"
import { bundleTar } from "@/lib/artifacts"
import type { FlowNode } from "@/lib/cluster"
import { cn } from "@/lib/utils"

export interface LogLine {
  id: string
  text: string
  tone: "default" | "success" | "warning" | "error" | "muted" | "cmd"
}
interface ApplyConsoleProps {
  open: boolean
  onClose: () => void
  logs: LogLine[]
  result: AnalyzeResponse | null
  nodes: FlowNode[]
  artifacts: GenerateResponse | null
  onSelect: (id: string) => void
  running: boolean
}
const TONE_CLASS: Record<LogLine["tone"], string> = {
  default: "text-foreground", success: "text-[var(--success)]", warning: "text-[var(--warning)]",
  error: "text-destructive", muted: "text-muted-foreground", cmd: "text-[var(--info)]",
}
function download(name: string, blob: Blob) {
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement("a")
  anchor.href = url; anchor.download = name; anchor.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
export function ApplyConsole({ open, onClose, logs, result, nodes, artifacts, onSelect, running }: ApplyConsoleProps) {
  const endRef = useRef<HTMLDivElement>(null)
  const [activeTab, setActiveTab] = useState("output")
  const [selectedPath, setSelectedPath] = useState("README.md")
  const [fileError, setFileError] = useState<string | null>(null)
  useEffect(() => { endRef.current?.scrollIntoView({ behavior: "smooth" }) }, [logs])
  if (!open) return null
  const files = artifacts?.artifacts ?? []
  const selected = files.find((file) => file.path === selectedPath) ?? files[0] ?? null
  const exportBundle = () => {
    if (!artifacts) return
    try {
      const data = bundleTar(artifacts.artifacts)
      download("helmsman-" + artifacts.topology_hash.slice(0, 12) + ".tar", new Blob([data], { type: "application/x-tar" }))
      setFileError(null)
    } catch (failure) { setFileError(failure instanceof Error ? failure.message : "Bundle download failed.") }
  }
  return (
    <section aria-label="Generated plan and artifacts" className="flex h-[360px] shrink-0 flex-col border-t border-border bg-card">
      <Tabs value={activeTab} onValueChange={setActiveTab} className="flex h-full flex-col gap-0">
        <div className="flex items-center justify-between border-b border-border px-3">
          <TabsList className="h-11 bg-transparent p-0">
            <TabsTrigger value="output" className="gap-1.5"><Terminal className="size-3.5" />Output{running && <span className="size-1.5 animate-pulse rounded-full bg-[var(--warning)]" />}</TabsTrigger>
            <TabsTrigger value="plan" className="gap-1.5"><ListChecks className="size-3.5" />Installation order</TabsTrigger>
            <TabsTrigger value="files" className="gap-1.5"><FileCode2 className="size-3.5" />Files{files.length > 0 && <span className="text-muted-foreground">({files.length})</span>}</TabsTrigger>
          </TabsList>
          <div className="flex items-center gap-2">
            <Button disabled={!artifacts} variant="outline" size="sm" onClick={exportBundle}><Download className="size-3.5" />Download bundle</Button>
            <Button variant="ghost" size="icon-sm" onClick={onClose} aria-label="Close generated artifacts"><X className="size-4" /></Button>
          </div>
        </div>
        <TabsContent value="output" className="m-0 min-h-0 flex-1">
          <ScrollArea className="h-full"><div className="p-3 font-mono text-xs leading-relaxed">
            {logs.length === 0 ? <p className="text-muted-foreground">Waiting for generation…</p> : logs.map((line) => <div key={line.id} className={cn("whitespace-pre-wrap", TONE_CLASS[line.tone])}>{line.text}</div>)}
            <div ref={endRef} />
          </div></ScrollArea>
        </TabsContent>
        <TabsContent value="plan" className="m-0 min-h-0 flex-1">
          <ScrollArea className="h-full">
            {artifacts ? <ol aria-label="Installation steps" className="space-y-2 p-3">{artifacts.steps.map((step) => (
              <li key={step.id} className="rounded-lg border border-border p-3 text-xs">
                <p className="font-semibold">Stage {step.stage + 1} · {step.title}</p>
                <p className="mt-1 text-muted-foreground">{step.scope === "operator" ? "Operator machine" : step.host}</p>
                <button onClick={() => { setSelectedPath(step.artifact_path); setActiveTab("files") }} className="mt-1 font-mono text-primary">{step.artifact_path}</button>
                <p className="mt-1 break-words text-muted-foreground">{step.depends_on.length ? "After: " + step.depends_on.join(", ") : "No prerequisites"}</p>
                {step.node_id && <button onClick={() => onSelect(step.node_id)} className="mt-1 text-primary hover:underline">Inspect component</button>}
              </li>
            ))}</ol> : result ? <ApplicationPlan result={result} nodes={nodes} onSelect={onSelect} /> : <p className="p-3 text-sm">Analysis is required.</p>}
          </ScrollArea>
        </TabsContent>
        <TabsContent value="files" className="m-0 flex min-h-0 flex-1">
          <ScrollArea className="w-[250px] shrink-0 border-r border-border">
            <nav aria-label="Installation files" className="flex flex-col gap-1 p-2">
              {files.map((file) => <button key={file.path} onClick={() => setSelectedPath(file.path)} aria-current={selected?.path === file.path ? "true" : undefined}
                className={cn("break-all rounded p-2 text-left font-mono text-[11px] hover:bg-secondary", selected?.path === file.path && "bg-secondary text-primary")}>
                {file.path}
              </button>)}
            </nav>
          </ScrollArea>
          <div className="flex min-w-0 flex-1 flex-col">
            <div className="flex items-center justify-between gap-2 border-b border-border px-3 py-1.5">
              <p className="break-all font-mono text-xs">{selected?.path ?? "Generate files for the current topology."}</p>
              <div className="flex shrink-0 gap-1">
                <Button disabled={!selected} variant="ghost" size="sm" onClick={() => navigator.clipboard?.writeText(selected!.content)}><Copy className="size-3.5" />Copy</Button>
                <Button disabled={!selected} variant="ghost" size="sm" onClick={() => download(selected!.path.split("/").at(-1)!, new Blob([selected!.content], { type: "text/plain" }))}><Download className="size-3.5" />File</Button>
              </div>
            </div>
            <ScrollArea className="min-h-0 flex-1"><pre className="p-3 font-mono text-xs">{selected?.content ?? "Generate an installation bundle."}</pre></ScrollArea>
            {selected && <p className="break-all border-t border-border px-3 py-1 text-[10px] text-muted-foreground">Mode {selected.mode} · SHA-256 {selected.sha256}</p>}
          </div>
        </TabsContent>
      </Tabs>
      {fileError && <p role="alert" className="px-3 py-1 text-xs text-destructive">{fileError}</p>}
    </section>
  )
}
