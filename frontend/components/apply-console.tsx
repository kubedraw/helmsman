"use client"

import { useEffect, useRef } from "react"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Button } from "@/components/ui/button"
import { Tabs, TabsList, TabsTrigger, TabsContent } from "@/components/ui/tabs"
import { ApplicationPlan } from "@/components/topology-analysis-panel"
import { Terminal, X, FileCode2, ListChecks, Download, Copy } from "lucide-react"
import type { AnalyzeResponse, GenerateResponse } from "@/lib/api"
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
export function ApplyConsole({ open, onClose, logs, result, nodes, artifacts, onSelect, running }: ApplyConsoleProps) {
  const endRef = useRef<HTMLDivElement>(null)
  useEffect(() => { endRef.current?.scrollIntoView({ behavior: "smooth" }) }, [logs])
  if (!open) return null
  const files = [
    { key: "yaml", label: "kubeadm-config", name: "kubeadm-config.yaml", text: artifacts?.kubeadm_config },
    { key: "provision", label: "Provision script", name: "provision.sh", text: artifacts?.provision_script },
    { key: "join", label: "Join script", name: "join.sh", text: artifacts?.join_script },
  ]
  const download = (name: string, text: string) => {
    const url = URL.createObjectURL(new Blob([text], { type: "text/plain" }))
    const anchor = document.createElement("a")
    anchor.href = url; anchor.download = name; anchor.click()
    URL.revokeObjectURL(url)
  }
  return (
    <section aria-label="Generated plan and artifacts" className="flex h-[320px] shrink-0 flex-col border-t border-border bg-card">
      <Tabs defaultValue="output" className="flex h-full flex-col gap-0">
        <div className="flex items-center justify-between border-b border-border px-3">
          <TabsList className="h-11 bg-transparent p-0">
            <TabsTrigger value="output" className="gap-1.5"><Terminal className="size-3.5" />Output{running && <span className="size-1.5 animate-pulse rounded-full bg-[var(--warning)]" />}</TabsTrigger>
            <TabsTrigger value="plan" className="gap-1.5"><ListChecks className="size-3.5" />Application order</TabsTrigger>
            {files.map((file) => <TabsTrigger key={file.key} value={file.key} className="gap-1.5"><FileCode2 className="size-3.5" />{file.label}</TabsTrigger>)}
          </TabsList>
          <Button variant="ghost" size="icon-sm" onClick={onClose} aria-label="Close generated artifacts"><X className="size-4" /></Button>
        </div>
        <TabsContent value="output" className="m-0 min-h-0 flex-1">
          <ScrollArea className="h-full"><div className="p-3 font-mono text-xs leading-relaxed">
            {logs.length === 0 ? <p className="text-muted-foreground">Waiting for generation…</p> : logs.map((line) => <div key={line.id} className={cn("whitespace-pre-wrap", TONE_CLASS[line.tone])}>{line.text}</div>)}
            <div ref={endRef} />
          </div></ScrollArea>
        </TabsContent>
        <TabsContent value="plan" className="m-0 min-h-0 flex-1">
          <ScrollArea className="h-full">{result ? <ApplicationPlan result={result} nodes={nodes} onSelect={onSelect} /> : <p className="p-3 text-sm">Analysis is required.</p>}</ScrollArea>
        </TabsContent>
        {files.map((file) => <TabsContent key={file.key} value={file.key} className="m-0 flex min-h-0 flex-1 flex-col">
          <div className="flex justify-end gap-2 border-b border-border px-3 py-1.5">
            <Button disabled={!file.text} variant="ghost" size="sm" onClick={() => navigator.clipboard?.writeText(file.text!)}><Copy className="size-3.5" />Copy</Button>
            <Button disabled={!file.text} variant="ghost" size="sm" onClick={() => download(file.name, file.text!)}><Download className="size-3.5" />{file.name}</Button>
          </div>
          <ScrollArea className="min-h-0 flex-1"><pre className="p-3 font-mono text-xs">{file.text ?? "Generate artifacts for the current topology."}</pre></ScrollArea>
        </TabsContent>)}
      </Tabs>
    </section>
  )
}
