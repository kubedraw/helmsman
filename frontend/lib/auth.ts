const TOKEN_KEY = "helmsman_token"

const API_BASE = process.env.NEXT_PUBLIC_API_BASE ?? "/api"

export interface AuthUser {
  id: string
  email: string
  role: string
}

export interface LoginResult {
  token: string
}

export interface RegisterResult {
  id: string
  email: string
  role: string
}

function parseError(text: string, fallback: string) {
  try {
    const data = JSON.parse(text) as { error?: string }
    if (data.error) return data.error
  } catch {
    /* plain text */
  }
  return text.trim() || fallback
}

export function getToken(): string | null {
  if (typeof window === "undefined") return null
  return localStorage.getItem(TOKEN_KEY)
}

export function setToken(token: string) {
  localStorage.setItem(TOKEN_KEY, token)
}

export function clearToken() {
  localStorage.removeItem(TOKEN_KEY)
}

/** Decode JWT payload without verifying signature (gateway verifies). */
export function userFromToken(token: string): AuthUser | null {
  try {
    const part = token.split(".")[1]
    if (!part) return null
    const json = atob(part.replace(/-/g, "+").replace(/_/g, "/"))
    const claims = JSON.parse(json) as {
      user_id?: string
      email?: string
      role?: string
      exp?: number
    }
    if (claims.exp && claims.exp * 1000 < Date.now()) return null
    if (!claims.user_id || !claims.email) return null
    return {
      id: claims.user_id,
      email: claims.email,
      role: claims.role ?? "viewer",
    }
  } catch {
    return null
  }
}

export async function loginRequest(email: string, password: string): Promise<LoginResult> {
  const res = await fetch(`${API_BASE}/auth/login`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ email, password }),
  })
  const text = await res.text()
  if (!res.ok) throw new Error(parseError(text, "Invalid credentials"))
  return JSON.parse(text) as LoginResult
}

export async function registerRequest(email: string, password: string): Promise<RegisterResult> {
  const res = await fetch(`${API_BASE}/auth/register`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ email, password }),
  })
  const text = await res.text()
  if (!res.ok) throw new Error(parseError(text, "Could not create account"))
  return JSON.parse(text) as RegisterResult
}
