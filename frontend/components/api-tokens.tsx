"use client"
import { useState } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { DialogBox } from "@/components/ui/dialog"
import { listAPITokens, createAPIToken, revokeAPIToken, type APIToken } from "@/lib/tokens"

const choices = ["projects:read", "projects:write", "jobs:read", "jobs:write", "artifacts:read", "teams:read", "teams:write", "templates:read", "templates:write", "topology:read", "generation:write", "execution:run", "catalog:read"]
export function APITokens() {
 const [open, setOpen] = useState(false)
 const [items, setItems] = useState<APIToken[]>([])
 const [name, setName] = useState("")
 const [days, setDays] = useState(30)
 const [scopes, setScopes] = useState(["projects:read", "jobs:read", "artifacts:read", "catalog:read"])
 const [secret, setSecret] = useState("")
 const [error, setError] = useState("")
 const [busy, setBusy] = useState(false)
 const [checkedAt, setCheckedAt] = useState(0)
 const run = async (action: () => Promise<void>) => {
  setBusy(true); setError("")
  try { await action() } catch (failure) { setError(failure instanceof Error ? failure.message : "Token operation failed") }
  finally { setBusy(false) }
 }
 const refresh = async () => { const current = await listAPITokens(); setCheckedAt(Date.now()); setItems(current) }
 return <>
  <Button size="sm" variant="ghost" onClick={() => { setOpen(true); void run(refresh) }}>API tokens</Button>
  <DialogBox open={open} onOpenChange={(value) => { setOpen(value); if (!value) setSecret("") }} title="API tokens for CLI"
   description="Scopes restrict operations. Your project and team permissions still apply.">
   <div className="flex flex-col gap-3">
    <Input aria-label="API token name" value={name} onChange={(e) => setName(e.target.value)} maxLength={100} placeholder="CLI token name" />
    <label className="text-sm">Valid for days <Input aria-label="Token lifetime" type="number" min={1} max={90} value={days} onChange={(e) => setDays(Number(e.target.value))} /></label>
    <div className="grid grid-cols-2 gap-2 text-xs">{choices.map((scope) => <label key={scope}>
     <input type="checkbox" checked={scopes.includes(scope)} onChange={(e) => setScopes(e.target.checked ? [...scopes, scope] : scopes.filter((v) => v !== scope))} /> {scope}
    </label>)}</div>
    <Button disabled={busy || !name.trim() || !scopes.length || !Number.isInteger(days) || days < 1 || days > 90}
     onClick={() => void run(async () => { setSecret(""); const result = await createAPIToken(name.trim(), scopes, new Date(Date.now() + days * 86400000).toISOString()); setSecret(result.token); await refresh() })}>Create token</Button>
    {secret && <div className="rounded border border-primary p-2 text-sm">
     <p>Copy this token now. It will be shown only once.</p>
     <Input aria-label="New API token" type="password" readOnly value={secret} autoComplete="off" />
     <Button size="sm" variant="outline" onClick={() => void run(() => navigator.clipboard.writeText(secret))}>Copy token</Button>
    </div>}
    <div className="max-h-60 overflow-auto">{items.map((item) => <div key={item.id} className="flex items-center justify-between gap-2 border-b p-2 text-xs">
     <span>{item.name} · {item.revoked_at ? "revoked" : new Date(item.expires_at).getTime() <= checkedAt ? "expired" : "active"} · {new Date(item.expires_at).toLocaleString()}<br />{item.scopes.join(", ")}</span>
     {!item.revoked_at && <Button size="sm" variant="destructive" disabled={busy} onClick={() => void run(async () => { await revokeAPIToken(item.id); setSecret(""); await refresh() })}>Revoke</Button>}
    </div>)}</div>
    {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
   </div>
  </DialogBox>
 </>
}
