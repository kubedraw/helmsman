import { getCSRF, sessionRevision } from "./session-state.ts"
import type { components, paths } from "./api.generated"

export const API_BASE = "/api/v1"
export type ApiPath = Exclude<keyof paths, "/health" | "/api/v1/openapi.yaml">
type FieldError = components["schemas"]["FieldError"]
type ErrorCode = components["schemas"]["ErrorCode"]

export class ApiError extends Error {
  readonly status: number
  readonly code: ErrorCode | "http_error" | "invalid_response"
  readonly requestId: string | null
  readonly details: FieldError[]

  constructor(message: string, status: number, code: ApiError["code"], requestId: string | null, details: FieldError[] = []) {
    super(message)
    this.name = "ApiError"
    this.status = status
    this.code = code
    this.requestId = requestId
    this.details = details
  }
}

export function responseError(response: Response, body: unknown): ApiError {
  const requestId = response.headers.get("X-Request-ID")
  const envelope = body as components["schemas"]["ErrorResponse"] | undefined
  if (envelope && typeof envelope.error === "object" && envelope.error !== null &&
    typeof envelope.error.message === "string" && typeof envelope.error.code === "string") {
    const details = Array.isArray(envelope.error.details)
      ? envelope.error.details.filter((value) => typeof value?.field === "string" && typeof value?.message === "string")
      : []
    return new ApiError(envelope.error.message, response.status, envelope.error.code, envelope.request_id || requestId, details)
  }
  return new ApiError("Request failed (HTTP " + response.status + ")", response.status, "http_error", requestId)
}

interface JSONRequestOptions extends RequestInit {
  onUnauthorized?: () => void
  pathParams?: Record<string, string>
  queryParams?: Record<string, string | number | undefined>
}

export async function requestJSON<T>(path: ApiPath, options: JSONRequestOptions = {}): Promise<T> {
  const { onUnauthorized, pathParams, queryParams, ...init } = options
  const headers = new Headers(init.headers)
  headers.set("Accept", "application/json")
  if (init.body != null) headers.set("Content-Type", "application/json")
  if (!["GET","HEAD","OPTIONS"].includes((init.method ?? "GET").toUpperCase()) && !headers.has("X-Helmsman-CSRF") && getCSRF()) headers.set("X-Helmsman-CSRF",getCSRF())
  const relativePath = path.slice("/api/v1".length).replace(/\{(\w+)\}/g, (_, name: string) => {
    const value = pathParams?.[name]
    if (value === undefined) throw new Error("Missing API path parameter: " + name)
    return encodeURIComponent(value)
  })
  const query = new URLSearchParams()
  for (const [name, value] of Object.entries(queryParams ?? {})) if (value !== undefined) query.set(name, String(value))
  const suffix = query.size ? "?" + query.toString() : ""
  const revision = sessionRevision()
  const response = await fetch(API_BASE + relativePath + suffix, { ...init, headers, credentials: "same-origin", cache: "no-store" })
  if (response.status === 401 && revision === sessionRevision()) onUnauthorized?.()
  if (response.status === 204) return undefined as T

  const text = await response.text()
  let body: unknown
  try { body = JSON.parse(text) } catch { /* handled below */ }
  if (!response.ok) {
    throw responseError(response, body)
  }
  if (body === undefined) {
    throw new ApiError("The server returned invalid JSON", response.status, "invalid_response", response.headers.get("X-Request-ID"))
  }
  return body as T
}
