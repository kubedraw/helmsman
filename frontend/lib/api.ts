import type { Edge } from "@xyflow/react"
import type { FlowNode } from "./cluster"
import type { components } from "./api.generated"
import { clearSession } from "./auth.ts"
import { requestJSON, type ApiPath } from "./http.ts"

export type BackendNode = components["schemas"]["Node"]
export type BackendEdge = components["schemas"]["Edge"]
export type BackendTopology = components["schemas"]["Topology"]
export type ValidateResponse = components["schemas"]["ValidateResponse"]
export type AnalyzeResponse = components["schemas"]["AnalyzeResponse"]
export type GenerateResponse = components["schemas"]["GenerateResponse"]
export type Project = components["schemas"]["Project"]
export type ProjectRevision = components["schemas"]["ProjectRevision"]
export type ProjectRevisionPage = components["schemas"]["ProjectRevisionPage"]
export type CreateProjectRequest = components["schemas"]["CreateProjectRequest"]
export type UpdateProjectRequest = components["schemas"]["UpdateProjectRequest"]
export type ApplyRequest = components["schemas"]["ApplyRequest"]

/** Map React Flow state to the shared topology DTO; properties are always strings. */
export function toBackendTopology(nodes: FlowNode[], edges: Edge[]): BackendTopology {
  return {
    nodes: nodes.map((node) => {
      const properties: Record<string, string> = Object.fromEntries(
        Object.entries(node.data.config ?? {}).map(([key, value]) => [key, String(value)]),
      )
      return {
        id: node.id,
        type: node.data.kind,
        name: properties.hostname || node.data.label || node.id,
        ip: properties.ip || properties.vip || "",
        properties,
      }
    }),
    edges: edges.map((edge) => ({ id: edge.id, source: edge.source, target: edge.target })),
  }
}

function api<T>(path: ApiPath, init?: RequestInit & { pathParams?: Record<string, string> }): Promise<T> {
  return requestJSON<T>(path, { ...init, onUnauthorized: clearSession })
}

export function validateTopologyRemote(topology: BackendTopology) {
  return api<ValidateResponse>("/api/v1/validate", { method: "POST", body: JSON.stringify({ topology }) })
}

export function generateFromTopology(topology: BackendTopology, kubernetesVersion?: string, options?: Pick<RequestInit, "signal">) {
  return api<GenerateResponse>("/api/v1/generate", {
    ...options, method: "POST",
    body: JSON.stringify({ topology, ...(kubernetesVersion ? { kubernetes_version: kubernetesVersion } : {}) }),
  })
}

export function fetchCatalog(options?: Pick<RequestInit, "signal">) { return api<components["schemas"]["Catalog"]>("/api/v1/catalog", options) }
type ProjectOptions = Pick<RequestInit, "signal">
export function listProjects(options?: ProjectOptions) { return api<Project[]>("/api/v1/projects", options) }
export function getProject(id: string, options?: ProjectOptions) { return api<Project>("/api/v1/projects/{id}", { ...options, pathParams: { id } }) }
export function createProject(request: CreateProjectRequest, options?: ProjectOptions) {
  return api<Project>("/api/v1/projects", { ...options, method: "POST", body: JSON.stringify(request) })
}
export function updateProject(id: string, request: UpdateProjectRequest, options?: ProjectOptions) {
  return api<Project>("/api/v1/projects/{id}", { ...options, pathParams: { id }, method: "PUT", body: JSON.stringify(request) })
}
export function deleteProject(id: string, expectedRevision: number, options?: ProjectOptions) {
  return requestJSON<void>("/api/v1/projects/{id}", { ...options, pathParams: { id }, queryParams: { expected_revision: expectedRevision }, onUnauthorized: clearSession, method: "DELETE" })
}
export function analyzeTopology(topology: BackendTopology, options?: Pick<RequestInit, "signal">) {
  return api<AnalyzeResponse>("/api/v1/analyze", { ...options, method: "POST", body: JSON.stringify({ topology }) })
}
export function applyCommand(request: ApplyRequest) {
  return api<components["schemas"]["ApplyResponse"]>("/api/v1/apply", { method: "POST", body: JSON.stringify(request) })
}

export function listProjectRevisions(id: string, before?: number, options?: ProjectOptions) {
  return requestJSON<ProjectRevisionPage>("/api/v1/projects/{id}/revisions", {
    ...options, pathParams: { id }, queryParams: { before }, onUnauthorized: clearSession,
  })
}
export function getProjectRevision(id: string, revision: number, options?: ProjectOptions) {
  return api<ProjectRevision>("/api/v1/projects/{id}/revisions/{revision}", {
    ...options, pathParams: { id, revision: String(revision) },
  })
}
export function restoreProjectRevision(id: string, revision: number, expectedRevision: number, options?: ProjectOptions) {
  return api<Project>("/api/v1/projects/{id}/revisions/{revision}/restore", {
    ...options, method: "POST", pathParams: { id, revision: String(revision) },
    body: JSON.stringify({ expected_revision: expectedRevision }),
  })
}
