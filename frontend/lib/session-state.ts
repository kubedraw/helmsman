import type { components } from "./api.generated"

export interface AuthUser {
 id: string
 email: string
 role: components["schemas"]["Role"]
 expiresAt: number
}
export type SessionSnapshot = { user: AuthUser; csrfToken: string } | null | undefined
let snapshot: SessionSnapshot
let revision = 0
const listeners = new Set<() => void>()
export const getSession = (): SessionSnapshot => typeof window === "undefined" ? undefined : snapshot
export const getServerSession = (): undefined => undefined
export const sessionRevision = () => revision
export function invalidateSessionRequests() { return ++revision }
export function publishSession(value: SessionSnapshot) {
 ++revision
 if (typeof window === "undefined") return
 snapshot = value
 for (const listener of listeners) listener()
}
export function clearSession() { publishSession(null) }
export function subscribeSession(listener: () => void) {
 listeners.add(listener)
 return () => { listeners.delete(listener) }
}
export const getCSRF = () => getSession()?.csrfToken ?? ""
