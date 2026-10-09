"use client"

import { Button } from "@/components/ui/button"
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip"
import type { ValidationIssue } from "@/lib/cluster"
import { withAlpha } from "@/lib/catalog"
import { useAuth } from "@/components/auth-provider"
import {
  Hexagon,
  Play,
  Loader2,
  Trash2,
  LayoutTemplate,
  ListChecks,
  AlertTriangle,
  CircleCheck,
  CircleAlert,
  LogOut,
} from "lucide-react"

interface TopbarProps {
  nodeCount: number
  edgeCount: number
  issues: ValidationIssue[]
  analysisPending: boolean
  analysisReady: boolean
  onAnalysis: () => void
  running: boolean
  onApply: () => void
  onClear: () => void
  onLoadTemplate: () => void
  editingDisabled?: boolean
  onLogout?: () => void
}

export function Topbar({ nodeCount, edgeCount, issues, analysisPending, analysisReady, onAnalysis, running, onApply, onClear, onLoadTemplate, editingDisabled = false, onLogout }: TopbarProps) {
  const { user, logout } = useAuth()
  const errors = issues.filter((i) => i.level === "error")
  const warnings = issues.filter((i) => i.level === "warning")
  const canWrite = user?.role === "editor" || user?.role === "admin"
  const canApply = analysisReady && canWrite && nodeCount > 0 && errors.length === 0 && !running && !editingDisabled

  return (
    <header className="flex h-14 shrink-0 items-center gap-4 border-b border-border bg-sidebar px-4">
      <div className="flex items-center gap-2.5">
        <div className="flex size-8 items-center justify-center rounded-lg bg-primary text-primary-foreground">
          <Hexagon className="size-4.5" />
        </div>
        <div className="leading-tight">
          <p className="text-sm font-semibold">Helmsman</p>
          <p className="font-mono text-[10px] text-muted-foreground">kubeadm cluster designer</p>
        </div>
      </div>

      <div className="mx-1 h-7 w-px bg-border" />

      <div className="flex items-center gap-1.5">
        <Stat label="nodes" value={nodeCount} />
        <Stat label="links" value={edgeCount} />
      </div>

      <div className="flex items-center gap-2">
        {analysisPending && <span role="status" className="text-xs text-muted-foreground">Analyzing topology…</span>}
        {errors.length > 0 ? (
          <ValidationPill tone="error" icon={CircleAlert} count={errors.length} issues={errors} label="error" />
        ) : null}
        {warnings.length > 0 ? (
          <ValidationPill tone="warning" icon={AlertTriangle} count={warnings.length} issues={warnings} label="warning" />
        ) : null}
        {analysisReady && errors.length === 0 && warnings.length === 0 && nodeCount > 0 ? (
          <span className="inline-flex items-center gap-1.5 rounded-full border border-[var(--success)]/30 bg-[var(--success)]/10 px-2.5 py-1 text-xs font-medium text-[var(--success)]">
            <CircleCheck className="size-3.5" />
            Valid topology
          </span>
        ) : null}
      </div>

      <div className="ml-auto flex items-center gap-2">
        {user ? (
          <div className="mr-1 flex items-center gap-2">
            <div className="hidden max-w-[180px] flex-col items-end leading-tight sm:flex">
              <span className="truncate text-xs font-medium">{user.email}</span>
              <span className="font-mono text-[10px] uppercase tracking-wide text-muted-foreground">
                {user.role}
              </span>
            </div>
            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    onClick={onLogout ?? logout}
                    disabled={running}
                    aria-label="Sign out"
                    className="text-muted-foreground"
                  >
                    <LogOut className="size-4" />
                  </Button>
                }
              />
              <TooltipContent>Sign out</TooltipContent>
            </Tooltip>
            <div className="mx-1 hidden h-7 w-px bg-border sm:block" />
          </div>
        ) : null}
        <Button variant="ghost" size="sm" onClick={onAnalysis} disabled={running} className="gap-1.5"><ListChecks className="size-4" />Analysis</Button>
        <Button variant="ghost" size="sm" onClick={onLoadTemplate} disabled={editingDisabled} className="gap-1.5">
          <LayoutTemplate className="size-4" />
          HA Template
        </Button>
        <Button variant="ghost" size="sm" onClick={onClear} disabled={editingDisabled} className="gap-1.5 text-muted-foreground">
          <Trash2 className="size-4" />
          Clear
        </Button>
        <Button title={!canWrite ? "An editor or admin role is required" : undefined} onClick={onApply} disabled={!canApply} size="sm" className="gap-1.5 font-medium">
          {running ? <Loader2 className="size-4 animate-spin" /> : <Play className="size-4" />}
          {running ? "Generating…" : "Generate artifacts"}
        </Button>
      </div>
    </header>
  )
}

function Stat({ label, value }: { label: string; value: number }) {
  return (
    <div className="flex items-baseline gap-1.5 rounded-md bg-card px-2.5 py-1">
      <span className="font-mono text-sm font-semibold tabular-nums">{value}</span>
      <span className="font-mono text-[10px] uppercase tracking-wide text-muted-foreground">{label}</span>
    </div>
  )
}

function ValidationPill({
  tone,
  icon: Icon,
  count,
  issues,
  label,
}: {
  tone: "error" | "warning"
  icon: typeof AlertTriangle
  count: number
  issues: ValidationIssue[]
  label: string
}) {
  const color = tone === "error" ? "var(--destructive)" : "var(--warning)"
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <span
            className="inline-flex cursor-default items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs font-medium"
            style={{ borderColor: withAlpha(color, 30), background: withAlpha(color, 10), color }}
          >
            <Icon className="size-3.5" />
            {count} {label}
            {count > 1 ? "s" : ""}
          </span>
        }
      />
      <TooltipContent className="max-w-xs">
        <ul className="flex list-disc flex-col gap-1 pl-3 text-xs">
          {issues.map((i, idx) => (
            <li key={idx}>{i.message}</li>
          ))}
        </ul>
      </TooltipContent>
    </Tooltip>
  )
}
