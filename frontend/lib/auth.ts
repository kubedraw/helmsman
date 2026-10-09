import type { components } from "./api.generated"
import { requestJSON } from "./http.ts"

const TOKEN_KEY = "helmsman_token"
export const AUTH_CLEARED_EVENT = "helmsman:auth-cleared"
export const AUTH_CHANGED_EVENT = "helmsman:auth-changed"

export interface AuthUser {
  id: string
  email: string
  role: components["schemas"]["Role"]
  expiresAt: number
}

export type LoginResult = components["schemas"]["LoginResponse"]
export type RegisterResult = components["schemas"]["RegisterResponse"]

export function getToken(): string | null {
  if (typeof window === "undefined") return null
  return localStorage.getItem(TOKEN_KEY)
}

// A distinct server snapshot keeps hydration in the loading state.
export function getServerToken(): undefined {
  return undefined
}

export function subscribeToken(onChange: () => void): () => void {
  if (typeof window === "undefined") return () => {}
  const onStorage = (event: StorageEvent) => {
    if (event.key === TOKEN_KEY || event.key === null) onChange()
  }
  window.addEventListener(AUTH_CHANGED_EVENT, onChange)
  window.addEventListener(AUTH_CLEARED_EVENT, onChange)
  window.addEventListener("storage", onStorage)
  return () => {
    window.removeEventListener(AUTH_CHANGED_EVENT, onChange)
    window.removeEventListener(AUTH_CLEARED_EVENT, onChange)
    window.removeEventListener("storage", onStorage)
  }
}

export function setToken(token: string) {
  localStorage.setItem(TOKEN_KEY, token)
  window.dispatchEvent(new Event(AUTH_CHANGED_EVENT))
}

export function clearToken() {
  if (typeof window === "undefined") return
  localStorage.removeItem(TOKEN_KEY)
  window.dispatchEvent(new Event(AUTH_CLEARED_EVENT))
}

/** Decode UI identity only; every backend service verifies the token signature. */
export function userFromToken(token: string): AuthUser | null {
  try {
    const parts = token.split(".")
    if (parts.length !== 3 || !parts.every(Boolean)) return null
    const json = new TextDecoder().decode(
      Uint8Array.from(atob(parts[1].replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0)),
    )
    const claims = JSON.parse(json) as {
      user_id?: unknown
      sub?: unknown
      email?: unknown
      role?: unknown
      exp?: unknown
      iat?: unknown
    }
    if (
      typeof claims.exp !== "number" || !Number.isFinite(claims.exp) ||
      claims.exp * 1000 <= Date.now() ||
      typeof claims.iat !== "number" || !Number.isFinite(claims.iat) ||
      claims.iat * 1000 > Date.now() || claims.exp <= claims.iat ||
      typeof claims.user_id !== "string" ||
      !/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(claims.user_id) ||
      claims.sub !== claims.user_id ||
      typeof claims.email !== "string" || !claims.email ||
      (claims.role !== "viewer" && claims.role !== "editor" && claims.role !== "admin")
    ) return null
    return {
      id: claims.user_id,
      email: claims.email,
      role: claims.role,
      expiresAt: claims.exp * 1000,
    }
  } catch {
    return null
  }
}

export function loginRequest(email: string, password: string): Promise<LoginResult> {
  return requestJSON<LoginResult>("/api/v1/auth/login", {
    method: "POST",
    body: JSON.stringify({ email, password }),
  })
}

export function registerRequest(email: string, password: string): Promise<RegisterResult> {
  return requestJSON<RegisterResult>("/api/v1/auth/register", {
    method: "POST",
    body: JSON.stringify({ email, password }),
  })
}
