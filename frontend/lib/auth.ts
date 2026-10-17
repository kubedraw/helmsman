import type { components } from "./api.generated"
import { ApiError, requestJSON } from "./http.ts"
import { clearSession, getSession, publishSession, sessionRevision, invalidateSessionRequests } from "./session-state.ts"
export { clearSession, getSession, getServerSession, subscribeSession } from "./session-state.ts"
export type { AuthUser } from "./session-state.ts"

export type LoginResult = components["schemas"]["BrowserSession"]
export type RegisterResult = components["schemas"]["RegisterResponse"]
let channel: BroadcastChannel | undefined
let changing = false

function acceptSession(value: LoginResult) {
 const user = value?.user
 const expiresAt = Date.parse(user?.expires_at)
 if (!user || !/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(user.id) ||
     typeof user.email !== "string" || !user.email || !["viewer", "editor", "admin"].includes(user.role) ||
     typeof user.expires_at !== "string" || !Number.isFinite(expiresAt) || expiresAt <= Date.now() || typeof value.csrf_token !== "string" || !/^[A-Za-z0-9_-]{43}$/.test(value.csrf_token)) {
  throw new Error("The server returned an invalid browser session")
 }
 publishSession({ user: { id: user.id, email: user.email, role: user.role, expiresAt }, csrfToken: value.csrf_token })
}
export async function refreshSession() {
 if (changing) return
 const revision = sessionRevision()
 try {
  const value = await requestJSON<LoginResult>("/api/v1/auth/session")
  if (revision === sessionRevision()) acceptSession(value)
 } catch (error) {
  if (revision !== sessionRevision()) return
  if (error instanceof ApiError && error.status === 401) { clearSession(); return }
  throw error
 }
}
export async function loginRequest(email: string, password: string) {
 if (changing) throw new Error("A session change is already in progress")
 changing = true
 try {
 const revision = invalidateSessionRequests()
 const value = await requestJSON<LoginResult>("/api/v1/auth/session", {
  method: "POST", headers: { "X-Helmsman-CSRF": "login" }, body: JSON.stringify({ email, password }),
 })
 if (revision === sessionRevision()) { acceptSession(value); channel?.postMessage("changed") }
 return value
 } finally { changing = false }
}
export async function logoutRequest() {
 if (changing) throw new Error("A session change is already in progress")
 if (!getSession()) { clearSession(); return }
 changing = true
 invalidateSessionRequests()
 try {
  try { await requestJSON<void>("/api/v1/auth/session", { method: "DELETE" }) }
  catch (error) { if (!(error instanceof ApiError && error.status === 401)) throw error }
  clearSession()
  channel?.postMessage("changed")
 } finally { changing = false }
}
export function registerRequest(email: string, password: string): Promise<RegisterResult> {
 return requestJSON<RegisterResult>("/api/v1/auth/register", { method: "POST", body: JSON.stringify({ email, password }) })
}
export function watchBrowserSession(onError: (error: unknown) => void) {
 if (typeof window === "undefined") return () => {}
 // Remove the obsolete JavaScript-readable credential once; never import it.
 try { localStorage.removeItem("helmsman_token") } catch { /* Storage can be disabled. */ }
 const reload = () => { void refreshSession().catch(onError) }
 const visible = () => { if (document.visibilityState === "visible") reload() }
 window.addEventListener("focus", reload)
 document.addEventListener("visibilitychange", visible)
 if (typeof BroadcastChannel !== "undefined") { channel = new BroadcastChannel("helmsman-session"); channel.onmessage = reload }
 reload()
 return () => {
  window.removeEventListener("focus", reload)
  document.removeEventListener("visibilitychange", visible)
  channel?.close(); channel = undefined
 }
}
