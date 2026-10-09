import type { components, paths } from "./api.generated"

export const API_BASE = (process.env.NEXT_PUBLIC_API_BASE ?? "/api/v1").replace(/\/+$/, "")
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

interface JSONRequestOptions extends RequestInit {
  token?: string | null
  onUnauthorized?: () => void
  pathParams?: Record<string, string>
}

export async function requestJSON<T>(path: ApiPath, options: JSONRequestOptions = {}): Promise<T> {
  const { token, onUnauthorized, pathParams, ...init } = options
  const headers = new Headers(init.headers)
  headers.set("Accept", "application/json")
  if (init.body != null) headers.set("Content-Type", "application/json")
  if (token) headers.set("Authorization", "Bearer " + token)
  const relativePath = path.slice("/api/v1".length).replace(/\{(\w+)\}/g, (_, name: string) => {
    const value = pathParams?.[name]
    if (value === undefined) throw new Error("Missing API path parameter: " + name)
    return encodeURIComponent(value)
  })
  const response = await fetch(API_BASE + relativePath, { ...init, headers })
  if (response.status === 401) onUnauthorized?.()
  if (response.status === 204) return undefined as T

  const text = await response.text()
  let body: unknown
  try { body = JSON.parse(text) } catch { /* handled below */ }
  const requestId = response.headers.get("X-Request-ID")
  if (!response.ok) {
    const envelope = body as components["schemas"]["ErrorResponse"] | undefined
    if (envelope && typeof envelope.error === "object" && envelope.error !== null &&
        typeof envelope.error.message === "string" && typeof envelope.error.code === "string") {
      const details = Array.isArray(envelope.error.details)
        ? envelope.error.details.filter((value) => typeof value?.field === "string" && typeof value?.message === "string")
        : []
      throw new ApiError(envelope.error.message, response.status, envelope.error.code, envelope.request_id || requestId, details)
    }
    throw new ApiError("Request failed (HTTP " + response.status + ")", response.status, "http_error", requestId)
  }
  if (body === undefined) {
    throw new ApiError("The server returned invalid JSON", response.status, "invalid_response", requestId)
  }
  return body as T
}
