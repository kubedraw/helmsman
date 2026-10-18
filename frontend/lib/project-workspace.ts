import type { Edge, Viewport } from "@xyflow/react"
import type { CatalogByKind } from "./catalog"
import type { FlowNode } from "./cluster"
import type { components } from "./api.generated"
import { createProject, updateProject, deleteProject, getProject, listProjects, listProjectRevisions, getProjectRevision, restoreProjectRevision, type Project, type ProjectRevision, type ProjectRevisionPage } from "./api.ts"
import { ApiError } from "./http.ts"
import { serializeProjectGraph, restoreProjectGraph, projectFingerprint } from "./project-graph.ts"

type ProjectAPI = {
  create: typeof createProject
  update: typeof updateProject
  delete: typeof deleteProject
  get: typeof getProject
  list: typeof listProjects
  history: typeof listProjectRevisions
  revision: typeof getProjectRevision
  restore: typeof restoreProjectRevision
}
type SelectionStorage = Pick<Storage, "getItem" | "setItem" | "removeItem">
type Operation = "restore" | "list" | "open" | "save" | "delete" | "history" | "revision" | "restoreRevision" | null
export interface WorkspaceSnapshot {
  nodes: FlowNode[]
  edges: Edge[]
  name: string
  description: string
  project: Project | null
  projects: Project[]
  operation: Operation
  error: string | null
  notice: string | null
  baseline: string
  saveConflict: boolean
  revisions: ProjectRevisionPage["items"]
  historyCursor?: number
  selectedRevision: ProjectRevision | null
  restoreViewport?: Viewport
  viewRevision: number
  teamId: string | null
  teamRole: string | null
}

const emptyHistory = { revisions: [], historyCursor: undefined, selectedRevision: null }

const defaultAPI: ProjectAPI = { create: createProject, update: updateProject, delete: deleteProject, get: getProject, list: listProjects, history: listProjectRevisions, revision: getProjectRevision, restore: restoreProjectRevision }
function browserStorage(): SelectionStorage | undefined {
  try { return typeof window === "undefined" ? undefined : window.localStorage } catch { return undefined }
}

function requireRevision(project: Pick<Project, "revision">) {
  if (!Number.isSafeInteger(project.revision) || project.revision < 1) {
    throw new Error("The server returned an invalid project revision. Your draft has been kept.")
  }
}

function message(error: unknown) {
  if (error instanceof ApiError && error.requestId) return error.message + " (Request: " + error.requestId + ")"
  return error instanceof Error ? error.message : "The project operation failed."
}

export class ProjectWorkspace {
  private state: WorkspaceSnapshot
  private listeners = new Set<() => void>()
  private generation = 0
  private controller?: AbortController
  private camera?: Viewport
  private readonly globalCanWrite: boolean
  get canWrite() {
    if (this.state.project?.team_id || this.state.teamId) return ["owner","admin","editor"].includes(this.state.teamRole ?? this.state.project?.access_role ?? "")
    return this.globalCanWrite
  }
  get canManagePersonalTemplates() { return this.globalCanWrite }
  private readonly selectionKey: string
  private readonly api: ProjectAPI
  private readonly catalog: CatalogByKind
  private readonly storage?: SelectionStorage

  constructor(userId: string, role: components["schemas"]["Role"], initial: { nodes: FlowNode[]; edges: Edge[] },
      dependencies: { catalog: CatalogByKind; api?: ProjectAPI; storage?: SelectionStorage }) {
    this.globalCanWrite = role === "editor" || role === "admin"
    this.selectionKey = "helmsman:active-project:" + userId
    this.api = dependencies.api ?? defaultAPI
    this.catalog = dependencies.catalog
    this.storage = dependencies.storage ?? browserStorage()
    this.state = {
      ...initial, name: "Untitled project", description: "", project: null, projects: [],
      operation: null, error: null, notice: null, viewRevision: 0, teamId: null, teamRole: null,
      ...emptyHistory, saveConflict: false, baseline: projectFingerprint("Untitled project", "", initial.nodes, initial.edges),
    }
  }

  getSnapshot = () => this.state
  subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => { this.listeners.delete(listener) }
  }
  private patch(patch: Partial<WorkspaceSnapshot>) {
    this.state = { ...this.state, ...patch }
    for (const listener of this.listeners) listener()
  }
  isDirty() {
    return projectFingerprint(this.state.name, this.state.description, this.state.nodes, this.state.edges) !== this.state.baseline
  }
  setNodes = (value: FlowNode[] | ((nodes: FlowNode[]) => FlowNode[])) => {
    this.patch({ nodes: typeof value === "function" ? value(this.state.nodes) : value })
  }
  setEdges = (value: Edge[] | ((edges: Edge[]) => Edge[])) => {
    this.patch({ edges: typeof value === "function" ? value(this.state.edges) : value })
  }
  setName = (name: string) => this.patch({ name, notice: null })
  setDescription = (description: string) => this.patch({ description, notice: null })
  setViewport = (viewport: Viewport) => { this.camera = { ...viewport } }
  getViewport = () => this.camera ? { ...this.camera } : undefined
  loadTemplate = (template: components["schemas"]["SavedTemplate"]) => {
    if (this.state.operation) throw new Error("Wait for the current project operation")
    const graph = restoreProjectGraph(template.topology, this.catalog)
    this.camera = graph.viewport
    this.select(null)
    this.patch({ project: null, teamId: null, teamRole: null, name: template.name, description: template.description,
      nodes: graph.nodes, edges: graph.edges, restoreViewport: graph.viewport,
      viewRevision: this.state.viewRevision + 1, baseline: "", ...emptyHistory, saveConflict: false, error: null, notice: "Template loaded as a new draft." })
  }
  private select(id: string | null) {
    try {
      if (id) this.storage?.setItem(this.selectionKey, id)
      else this.storage?.removeItem(this.selectionKey)
    } catch { /* A blocked localStorage must not prevent saving to the server. */ }
  }
  private activate(project: Project) {
    requireRevision(project)
    const graph = restoreProjectGraph(project.topology, this.catalog)
    this.camera = graph.viewport
    this.select(project.id)
    this.patch({
      teamId: project.team_id ?? null, teamRole: project.access_role ?? null,
      project, name: project.name, description: project.description,
      nodes: graph.nodes, edges: graph.edges, restoreViewport: graph.viewport,
      viewRevision: this.state.viewRevision + 1, error: null, ...emptyHistory, saveConflict: false, notice: "Project opened.",
      baseline: projectFingerprint(project.name, project.description, graph.nodes, graph.edges),
    })
  }
  setTeam = (team: { id: string; role: string } | null) => {
    if (this.state.operation || this.state.project) return false
    this.patch({ teamId: team?.id ?? null, teamRole: team?.role ?? null, notice: null })
    return true
  }
  syncTeamRoles = (teams: { id: string; role: string }[]) => {
    if (this.state.teamId) this.patch({ teamRole: teams.find((team) => team.id === this.state.teamId)?.role ?? "viewer" })
  }
  newDraft = () => {
    if (this.state.operation) return false
    this.camera = undefined
    this.select(null)
    this.patch({ project: null, name: "Untitled project", description: "", nodes: [], edges: [],
      restoreViewport: undefined, viewRevision: this.state.viewRevision + 1, error: null, ...emptyHistory, saveConflict: false, notice: "New draft.",
      baseline: projectFingerprint("Untitled project", "", [], []) })
    return true
  }
  private async run(operation: Exclude<Operation, null>, action: (signal: AbortSignal, current: () => boolean) => Promise<void>) {
    if (this.state.operation) return false
    const generation = this.generation
    const controller = new AbortController()
    this.controller = controller
    const current = () => generation === this.generation && !controller.signal.aborted
    this.patch({ operation, error: null, notice: null })
    try {
      await action(controller.signal, current)
      return current()
    } catch (error) {
      if (current()) this.patch({ error: message(error) })
      return false
    } finally {
      if (current()) {
        this.controller = undefined
        this.patch({ operation: null })
      }
    }
  }

  initialize = async () => {
    this.generation++
    this.controller?.abort()
    this.controller = undefined
    if (this.state.operation) this.patch({ operation: null })
    let id: string | null = null
    try { id = this.storage?.getItem(this.selectionKey) ?? null } catch { /* no persisted selection */ }
    if (!id) return true
    return this.run("restore", async (signal, current) => {
      try {
        const project = await this.api.get(id, { signal })
        if (current()) this.activate(project)
      } catch (error) {
        if (current() && error instanceof ApiError && (error.status === 404 || error.status === 403)) this.select(null)
        throw error
      }
    })
  }
  dispose = () => { this.generation++; this.controller?.abort(); this.controller = undefined }

  loadList = () => this.run("list", async (signal, current) => {
    const projects = await this.api.list({ signal })
    if (current()) this.patch({ projects })
  })
  openProject = (id: string) => this.run("open", async (signal, current) => {
    const project = await this.api.get(id, { signal })
    if (current()) this.activate(project)
  })

  loadHistory = (older = false) => {
    const project = this.state.project
    if (!project || (older && !this.state.historyCursor)) return Promise.resolve(false)
    const before = older ? this.state.historyCursor : undefined
    return this.run("history", async (signal, current) => {
      const page = await this.api.history(project.id, before, { signal })
      let previous = before ?? Infinity
      for (const item of page.items) {
        requireRevision(item)
        if (item.project_id !== project.id || item.revision >= previous) throw new Error("The server returned invalid project history.")
        previous = item.revision
      }
      if (page.next_before !== undefined && (!Number.isSafeInteger(page.next_before) || page.next_before < 1 || page.next_before !== page.items.at(-1)?.revision)) throw new Error("The server returned an invalid history cursor.")
      if (current()) this.patch({
        revisions: older ? [...this.state.revisions, ...page.items.filter(item => !this.state.revisions.some(existing => existing.revision === item.revision))] : page.items,
        historyCursor: page.next_before,
        ...(!older ? { selectedRevision: null } : {}),
      })
    })
  }
  previewRevision = (revision: number) => {
    const project = this.state.project
    if (!project) return Promise.resolve(false)
    return this.run("revision", async (signal, current) => {
      const value = await this.api.revision(project.id, revision, { signal })
      requireRevision(value)
      if (value.project_id !== project.id || value.revision !== revision) throw new Error("The server returned another project revision.")
      restoreProjectGraph(value.topology, this.catalog)
      if (current()) this.patch({ selectedRevision: value })
    })
  }
  restoreRevision = (revision: number) => {
    const project = this.state.project
    if (!project || !this.canWrite || this.state.saveConflict) return Promise.resolve(false)
    return this.run("restoreRevision", async (signal, current) => {
      requireRevision(project)
      let saved: Project
      try { saved = await this.api.restore(project.id, revision, project.revision, { signal }) }
      catch (error) {
        if (current() && error instanceof ApiError && error.status === 409) this.patch({ saveConflict: true })
        throw error
      }
      if (saved.id !== project.id) throw new Error("The server returned another project.")
      if (current()) {
        this.activate(saved)
        this.patch({ notice: "Revision " + revision + " restored as revision " + saved.revision + ".",
          projects: [saved, ...this.state.projects.filter(item => item.id !== saved.id)] })
      }
    })
  }

  save = () => this.persist(false)
  saveCopy = () => this.persist(true)
  private async persist(copy: boolean) {
    if (!this.canWrite) { this.patch({ error: "Only editors and administrators can save projects." }); return false }
    if (copy && (!this.state.project || !this.state.saveConflict)) return false
    if (!copy && this.state.saveConflict) {
      this.patch({ error: "The project changed. Open the server version or save your changes as a copy." })
      return false
    }
    return this.run("save", async (signal, current) => {
      const { name, description, nodes, edges, project, teamId } = this.state
      const trimmedName = name.trim()
      if (!trimmedName || Array.from(trimmedName).length > 255) throw new Error("Enter a project name with 1 to 255 characters.")
      const savedName = copy ? Array.from(trimmedName).slice(0, 248).join("") + " (copy)" : trimmedName
      const topology = serializeProjectGraph(nodes, edges, this.camera)
      const baseline = projectFingerprint(savedName, description, nodes, edges)
      const payload = { name: savedName, description, topology }
      if (project) requireRevision(project)
      let saved: Project
      try {
        saved = project && !copy
          ? await this.api.update(project.id, { ...payload, expected_revision: project.revision }, { signal })
          : await this.api.create({ ...payload, ...(teamId ? { team_id: teamId } : {}) }, { signal })
      } catch (error) {
        if (current() && project && !copy && error instanceof ApiError && error.status === 409) {
          this.patch({ saveConflict: true })
        }
        throw error
      }
      requireRevision(saved)
      if (current()) {
        this.select(saved.id)
        // Keep edits made while the request was in flight.
        this.patch({ project: saved, baseline, ...emptyHistory, saveConflict: false,
          ...(this.state.name === name ? { name: savedName } : {}),
          notice: copy ? "Project saved as a separate copy." : "Project saved.",
          projects: [saved, ...this.state.projects.filter((item) => item.id !== saved.id)] })
      }
    })
  }

  canDeleteProject = (project: Project) => project.team_id
    ? ["owner", "admin", "editor"].includes(project.access_role ?? "")
    : this.globalCanWrite

  deleteProject = async (id: string, expectedRevision?: number) => {
    const selected = this.state.project?.id === id ? this.state.project : this.state.projects.find(project => project.id === id)
    if (!selected) { this.patch({ error: "Refresh the project list before deleting." }); return false }
    if (!this.canDeleteProject(selected)) { this.patch({ error: "Only project editors and administrators can delete projects." }); return false }
    return this.run("delete", async (signal, current) => {
      const revision = expectedRevision ?? selected.revision
      requireRevision({ revision })
      try { await this.api.delete(id, revision, { signal }) }
      catch (error) {
        if (current() && id === this.state.project?.id && error instanceof ApiError && error.status === 409) this.patch({ saveConflict: true })
        throw error
      }
      if (!current()) return
      const projects = this.state.projects.filter((project) => project.id !== id)
      if (this.state.project?.id === id) {
        this.camera = undefined
        this.select(null)
        this.patch({ project: null, name: "Untitled project", description: "", nodes: [], edges: [],
          restoreViewport: undefined, viewRevision: this.state.viewRevision + 1, ...emptyHistory, saveConflict: false,
          baseline: projectFingerprint("Untitled project", "", [], []) })
      }
      this.patch({ projects, notice: "Project deleted." })
    })
  }
}
