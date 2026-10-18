import { randomUUID } from "node:crypto"
type ProxyOptions = { backend?: string; fetcher?: typeof fetch; maxBytes?: number }
function failure(status: number, message: string, id: string) {
 return Response.json({ error: { code: status === 413 ? "payload_too_large" : status === 502 ? "upstream_unavailable" : "validation_failed", message }, request_id: id }, { status, headers: { "X-Request-ID": id } })
}
export async function proxyAPI(request: Request, path: string[], options: ProxyOptions = {}): Promise<Response> {
 const supplied = request.headers.get("X-Request-ID") ?? ""
 const id = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(supplied) ? supplied : randomUUID()
 if (path.length === 0 || path.some((part) => !/^[a-zA-Z0-9_.-]+$/.test(part) || part === "." || part === "..")) return failure(400, "Invalid API path", id)
 let target: URL
 try {
  const backend = new URL(options.backend ?? process.env.HELMSMAN_API_URL ?? "http://localhost:8000")
  if (!["http:", "https:"].includes(backend.protocol) || backend.username || backend.password || (backend.pathname !== "/" && backend.pathname !== "")) throw new Error("Invalid origin")
  target = new URL("/api/v1/" + path.map(encodeURIComponent).join("/") + new URL(request.url).search, backend)
 } catch { return failure(502, "API service configuration unavailable", id) }
 const limit = options.maxBytes ?? Number(process.env.HTTP_MAX_BODY_BYTES ?? 1048576)
 if (!Number.isSafeInteger(limit) || limit <= 0 || limit > 16777216) return failure(502, "API service configuration unavailable", id)
 const headers = new Headers({ "X-Request-ID": id })
 for (const name of ["Authorization", "Cookie", "Content-Type", "Accept", "Last-Event-ID", "Origin", "X-Helmsman-CSRF", "Sec-Fetch-Site"]) { const value = request.headers.get(name); if (value !== null) headers.set(name, value) }
 let body: Uint8Array<ArrayBuffer> | undefined
 if (request.body && request.method !== "GET" && request.method !== "HEAD") {
  if (Number(request.headers.get("Content-Length") ?? 0) > limit) return failure(413, "Request body too large", id)
  const reader = request.body.getReader()
  const chunks: Uint8Array[] = []; let size = 0
  try {
   for (;;) { const { value, done } = await reader.read(); if (done) break; size += value.byteLength; if (size > limit) { await reader.cancel(); return failure(413, "Request body too large", id) }; chunks.push(value) }
  } catch { return failure(400, "Invalid request body", id) } finally { reader.releaseLock() }
  body = new Uint8Array(size); let offset = 0; for (const chunk of chunks) { body.set(chunk, offset); offset += chunk.byteLength }
 }
 const connection = AbortSignal.timeout(65000)
 const signal = AbortSignal.any([request.signal, connection])
 try {
  const response = await (options.fetcher ?? fetch)(target, { method: request.method, headers, body, redirect: "manual", signal, cache: "no-store" })
  const outgoing = new Headers()
  for (const name of ["Content-Type", "Content-Disposition", "Cache-Control", "X-Request-ID", "X-Artifact-SHA256", "X-Project-ID", "X-Project-Revision", "X-Content-Type-Options", "WWW-Authenticate", "Retry-After", "Allow", "Location", "X-Accel-Buffering"]) { const value = response.headers.get(name); if (value !== null) outgoing.set(name, value) }
  // fetch decodes compressed responses; their original wire length is no longer valid.
  const encoding = response.headers.get("Content-Encoding")
  if (!encoding || encoding === "identity") {
   const length = response.headers.get("Content-Length")
   if (length !== null) outgoing.set("Content-Length", length)
  }
  for (const cookie of response.headers.getSetCookie()) outgoing.append("Set-Cookie", cookie)
  if (!outgoing.has("X-Request-ID")) outgoing.set("X-Request-ID", id)
  return new Response(response.body, { status: response.status, headers: outgoing })
 } catch { return failure(502, "API service unavailable", id) }
}
