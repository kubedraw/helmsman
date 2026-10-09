"use client"

import { ACCENT_VAR, withAlpha } from "@/lib/catalog"
import { fieldOptions, normalizeVersion } from "@/lib/catalog-settings"
import { useCatalog } from "@/components/catalog-provider"
import type { FlowNode } from "@/lib/cluster"
import type { components } from "@/lib/api.generated"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Button } from "@/components/ui/button"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Trash2, SlidersHorizontal, MousePointerClick } from "lucide-react"

interface InspectorProps {
  disabled?: boolean
  node: FlowNode | null
  nodeIndex: number
  clusters: string[]
  errors: components["schemas"]["FieldError"][]
  onChange: (nodeId: string, key: string, value: string | number) => void
  onRename: (nodeId: string, label: string) => void
  onDelete: (nodeId: string) => void
}
export function Inspector(props: InspectorProps) {
  return (
    <aside aria-label="Inspector" className="flex h-full w-[300px] shrink-0 flex-col border-l border-border bg-sidebar">
      <div className="flex items-center gap-2.5 border-b border-border px-4 py-3.5">
        <div className="flex size-8 items-center justify-center rounded-lg bg-primary/15 text-primary"><SlidersHorizontal className="size-4" /></div>
        <div><p className="text-sm font-semibold leading-tight">Inspector</p><p className="text-xs text-muted-foreground">Configure selected node</p></div>
      </div>
      {!props.node ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-3 px-8 text-center">
          <MousePointerClick className="size-8 text-muted-foreground" />
          <p className="text-sm text-muted-foreground">Select a node on the canvas to edit its configuration.</p>
        </div>
      ) : <ScrollArea className="flex-1"><InspectorBody {...props} node={props.node} /></ScrollArea>}
    </aside>
  )
}
function InspectorBody({ node, nodeIndex, errors, clusters, onChange, onRename, onDelete, disabled = false }: Omit<InspectorProps, "node"> & { node: FlowNode }) {
  const { catalog, byKind } = useCatalog()
  const spec = byKind[node.data.kind]
  const accent = ACCENT_VAR[spec.accent]
  const Icon = spec.icon
  const nodeErrors = errors.filter((error) => error.field === "nodes[" + nodeIndex + "]" || error.field.startsWith("nodes[" + nodeIndex + "]."))
  const generalErrors = nodeErrors.filter((error) => !error.field.includes(".properties.") || !Object.hasOwn(spec.settings_schema.properties, error.field.split(".").at(-1)!))
  const extra = Object.entries(node.data.config).filter(([key]) => !Object.hasOwn(spec.settings_schema.properties, key))
  const selectedVersion = String(node.data.config[spec.version_field ?? ""] ?? "")
  const selectedVariant = spec.variant_field ? String(node.data.config[spec.variant_field] ?? spec.settings_schema.properties[spec.variant_field].default) : ""
  const release = spec.versions.find((entry) => entry.version === normalizeVersion(selectedVersion) && (entry.variant ?? "") === selectedVariant)
  return (
    <div className="flex flex-col gap-5 p-4">
      <div className="flex items-start gap-3 rounded-xl border border-border bg-card p-3">
        <div className="flex size-10 shrink-0 items-center justify-center rounded-lg border" style={{ background: withAlpha(accent, 10), borderColor: withAlpha(accent, 25), color: accent }}><Icon className="size-5" /></div>
        <div className="min-w-0"><p className="text-sm font-semibold">{spec.label}</p><p className="text-xs leading-relaxed text-muted-foreground">{spec.description}</p></div>
      </div>
      {generalErrors.map((error) => <p role="alert" key={error.field + error.message} className="text-xs text-destructive">{error.message}</p>)}
      <div className="flex flex-col gap-2">
        <Label htmlFor="node-label" className="text-xs text-muted-foreground">Display Name</Label>
        <Input id="node-label" disabled={disabled} value={node.data.label} onChange={(event) => onRename(node.id, event.target.value)} className="h-9" />
      </div>
      <div className="flex flex-col gap-3.5">
        {spec.fields.map((field) => {
          const value = node.data.config[field.key] ?? field.default
          const text = field.key === spec.version_field ? normalizeVersion(String(value)) : String(value)
          const id = "setting-" + node.id + "-" + field.key
          const available = fieldOptions(catalog, spec, field.key, node.data.config, clusters)
          const issues = nodeErrors.filter((error) => error.field === "nodes[" + nodeIndex + "].properties." + field.key)
          const error = [...new Set(issues.map((issue) => issue.message))].join(" ")
          const required = spec.settings_schema.required.includes(field.key)
          return (
            <div key={field.key} className="flex flex-col gap-1.5">
              <Label htmlFor={id} className="text-xs text-muted-foreground">{field.label}</Label>
              {field.inputType === "select" ? (
                <Select disabled={disabled} value={text} onValueChange={(selected) => { if (selected !== null) onChange(node.id, field.key, String(selected)) }}>
                  <SelectTrigger id={id} aria-label={field.label} aria-invalid={!!error} aria-describedby={error ? id + "-error" : undefined} className="h-9 w-full"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    {!field.enum?.includes(text) && <SelectItem value={text} disabled>{text || "(empty)"} · saved value</SelectItem>}
                    {field.enum?.map((option) => <SelectItem key={option} value={option} disabled={!available.includes(option)} className="font-mono text-xs">{option}{available.includes(option) ? "" : " · incompatible"}</SelectItem>)}
                  </SelectContent>
                </Select>
              ) : (
                <Input id={id} disabled={disabled} type={field.inputType} value={String(value)} required={required}
                  min={field.minimum} max={field.maximum} minLength={field.minLength} maxLength={field.maxLength} step={field.inputType === "number" ? 1 : undefined}
                  aria-invalid={!!error} aria-describedby={error ? id + "-error" : undefined}
                  onChange={(event) => onChange(node.id, field.key, field.inputType === "number" && event.target.value !== "" ? Number(event.target.value) : event.target.value)}
                  className="h-9 font-mono text-xs" />
              )}
              {error && <p id={id + "-error"} role="alert" className="text-[11px] text-destructive">{error}</p>}
              {field.description && <p className="text-[11px] text-muted-foreground">{field.description}</p>}
            </div>
          )
        })}
      </div>
      {release && <p className="text-[11px] text-muted-foreground">Supports Kubernetes {release.kubernetes_minors.join(", ")}.{" "}
        <a href={release.source_url} target="_blank" rel="noreferrer" className="underline">Compatibility source</a>
      </p>}
      {extra.length > 0 && <div className="rounded-lg border border-border p-3 text-xs">
        <p className="mb-2 font-medium">Additional saved settings</p>
        <dl>{extra.map(([key, value]) => <div key={key} className="mb-1 break-all"><dt className="text-muted-foreground">{key}</dt><dd>{String(value)}</dd></div>)}</dl>
      </div>}
      <Button variant="outline" disabled={disabled} onClick={() => onDelete(node.id)} className="mt-1 w-full border-destructive/40 text-destructive hover:bg-destructive/10"><Trash2 className="size-4" />Remove Node</Button>
    </div>
  )
}
