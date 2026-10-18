import type { components } from "./api.generated"
import { requestJSON, responseError } from "./http.ts"
import { clearSession, sessionRevision } from "./session-state.ts"

export type ProjectBundle = components["schemas"]["ProjectBundle"]
const maxArchive = 48 * 1024 * 1024
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i
const hash = /^[a-f0-9]{64}$/
export function validatePackage(value: ProjectBundle) {
  if (!value || !uuid.test(value.id) || !uuid.test(value.project_id) || !uuid.test(value.created_by) ||
      !Number.isSafeInteger(value.revision) || value.revision < 1 || !hash.test(value.sha256) ||
      !hash.test(value.topology_hash) || !Number.isSafeInteger(value.size) || value.size < 1 || value.size > maxArchive ||
      !Number.isInteger(value.file_count) || value.file_count < 1 || value.file_count > 10000 ||
      typeof value.project_name !== "string" || typeof value.catalog_revision !== "string" ||
      typeof value.bundle_version !== "string" || typeof value.created_at !== "string" || !Number.isFinite(Date.parse(value.created_at))) throw new Error("The server returned invalid package metadata.")
  return value
}
export async function listProjectBundles(id: string, signal?: AbortSignal) {
  const items = await requestJSON<ProjectBundle[]>("/api/v1/projects/{id}/bundles", {signal, pathParams:{id}, onUnauthorized:clearSession})
  if (!Array.isArray(items) || items.length > 50) throw new Error("The server returned an invalid package list.")
  for (const item of items) if (validatePackage(item).project_id !== id) throw new Error("The server returned another project's packages.")
  return items
}
export async function createProjectBundle(id: string, revision: number, signal?: AbortSignal) {
  const value = validatePackage(await requestJSON<ProjectBundle>("/api/v1/projects/{id}/bundles", {
    method:"POST",body:JSON.stringify({revision}),signal,pathParams:{id},onUnauthorized:clearSession,
  }))
  if (value.project_id !== id || value.revision !== revision) throw new Error("The server saved another project revision.")
  return value
}
export function deleteProjectBundle(id: string, signal?: AbortSignal) {
  return requestJSON<void>("/api/v1/project-bundles/{id}", {method:"DELETE",signal,pathParams:{id},onUnauthorized:clearSession})
}
export async function downloadProjectBundle(value: ProjectBundle, signal?: AbortSignal) {
  validatePackage(value)
  const revision = sessionRevision()
  const response = await fetch("/api/v1/project-bundles/" + encodeURIComponent(value.id) + "/download", {
    signal, credentials:"same-origin",cache:"no-store",headers:{Accept:"application/x-tar"},
  })
  if (response.status === 401 && revision === sessionRevision()) clearSession()
  if (!response.ok) { let body:unknown; try {body=await response.json()} catch {} throw responseError(response,body) }
  if (response.headers.get("X-Artifact-SHA256") !== value.sha256 ||
      response.headers.get("X-Project-ID") !== value.project_id ||
      response.headers.get("X-Project-Revision") !== String(value.revision) ||
      response.headers.has("Content-Length") && Number(response.headers.get("Content-Length")) !== value.size) {
    await response.body?.cancel()
    throw new Error("Package download metadata does not match the saved revision.")
  }
  if (!response.body) throw new Error("The saved package has no content.")
  const content = new Uint8Array(value.size)
  const reader = response.body.getReader()
  let offset = 0
  try {
    while (true) {
      signal?.throwIfAborted()
      const chunk = await reader.read()
      if (chunk.done) break
      if (offset + chunk.value.length > content.length) {await reader.cancel();throw new Error("Package download exceeds its recorded size.")}
      content.set(chunk.value,offset);offset+=chunk.value.length
    }
  } finally {reader.releaseLock()}
  signal?.throwIfAborted()
  if (offset !== value.size) throw new Error("Package download is incomplete.")
  const digest = await crypto.subtle.digest("SHA-256",content)
  const actual = [...new Uint8Array(digest)].map(byte=>byte.toString(16).padStart(2,"0")).join("")
  signal?.throwIfAborted()
  if (actual !== value.sha256) throw new Error("Package archive checksum mismatch.")
  return new Blob([content],{type:"application/x-tar"})
}
