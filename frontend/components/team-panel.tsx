"use client"
import { useState } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { DialogBox } from "@/components/ui/dialog"
import type { ProjectWorkspace, WorkspaceSnapshot } from "@/lib/project-workspace"
import { listTeams, createTeam, listMembers, changeMember, type Team, type TeamMember } from "@/lib/teams"

export function TeamPanel({ workspace, state, locked }: { workspace: ProjectWorkspace; state: WorkspaceSnapshot; locked: boolean }) {
  const [open, setOpen] = useState(false)
  const [teams, setTeams] = useState<Team[]>([])
  const [members, setMembers] = useState<TeamMember[]>([])
  const [selected, setSelected] = useState<Team | null>(null)
  const [name, setName] = useState("")
  const [email, setEmail] = useState("")
  const [role, setRole] = useState("viewer")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const run = async (action: () => Promise<void>) => {
    setBusy(true); setError(null)
    try { await action() } catch (failure) { setError(failure instanceof Error ? failure.message : "Team operation failed") } finally { setBusy(false) }
  }
  const refresh = async () => {
    const current = await listTeams(); setTeams(current); workspace.syncTeamRoles(current)
  }
  const inspect = async (team: Team) => { setSelected(team); setMembers(await listMembers(team.id)) }
  const manage = selected?.role === "owner" || selected?.role === "admin"
  return <div className="flex items-center gap-2 border-b border-border px-3 py-1 text-xs">
    <span>Project ownership: {state.teamId ? "team" : "personal"}</span>
    <select aria-label="Project team" className="rounded border border-border bg-card p-1"
      value={state.teamId ?? ""} disabled={locked || !!state.project || busy}
      onChange={(event) => workspace.setTeam(teams.find((team) => team.id === event.target.value) ?? null)}>
      <option value="">Personal project</option>
      {teams.map((team) => <option key={team.id} value={team.id}>{team.name} · {team.role}</option>)}
      {state.teamId && !teams.some((team) => team.id === state.teamId) && <option value={state.teamId}>Current team</option>}
    </select>
    <Button size="sm" variant="ghost" onClick={() => { setOpen(true); void run(refresh) }}>Teams</Button>
    <DialogBox open={open} onOpenChange={setOpen} title="Teams and members" description="Team permissions apply to shared projects and runs.">
      <div className="flex flex-col gap-3">
        <Input aria-label="New team name" value={name} onChange={(event) => setName(event.target.value)} maxLength={255} />
        <Button disabled={busy || !name.trim() || !workspace.canManagePersonalTemplates} onClick={() => void run(async () => { const team = await createTeam(name.trim()); await refresh(); await inspect(team) })}>Create team</Button>
        <div className="max-h-32 overflow-auto">{teams.map((team) => <Button className="mr-1" key={team.id} size="sm" variant="outline" onClick={() => void run(() => inspect(team))}>{team.name} · {team.role}</Button>)}</div>
        {selected && <>
          <p className="text-sm">{selected.name}</p>
          {manage && <div className="flex flex-wrap gap-2">
            <Input aria-label="Member email" type="email" value={email} onChange={(event) => setEmail(event.target.value)} placeholder="Existing account email" />
            <select aria-label="Member role" className="rounded border border-border bg-card" value={role} onChange={(event) => setRole(event.target.value)}>
              <option value="viewer">viewer</option><option value="editor">editor</option>{selected.role === "owner" && <option value="admin">admin</option>}
            </select>
            <Button size="sm" disabled={busy || !email.trim()} onClick={() => void run(async () => { await changeMember(selected.id, email.trim(), role); await inspect(selected); await refresh() })}>Add or update member</Button>
          </div>}
          <div className="max-h-56 overflow-auto">{members.map((member) => <div key={member.user_id} className="flex items-center justify-between gap-2 p-1 text-sm">
            <span>{member.email} · {member.role}</span>
            {manage && member.role !== "owner" && (selected.role === "owner" || member.role !== "admin") &&
              <Button size="sm" variant="destructive" disabled={busy} onClick={() => void run(async () => { await changeMember(selected.id, member.email, member.role, true); await inspect(selected); await refresh() })}>Remove member</Button>}
          </div>)}</div>
        </>}
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      </div>
    </DialogBox>
  </div>
}
