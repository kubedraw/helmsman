"use client"

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useSyncExternalStore,
  type ReactNode,
} from "react"
import {
  clearToken,
  getToken,
  getServerToken,
  loginRequest,
  registerRequest,
  setToken,
  subscribeToken,
  userFromToken,
  type AuthUser,
} from "@/lib/auth"

interface AuthContextValue {
  user: AuthUser | null
  ready: boolean
  login: (email: string, password: string) => Promise<void>
  register: (email: string, password: string) => Promise<void>
  logout: () => void
}

const AuthContext = createContext<AuthContextValue | null>(null)

export function AuthProvider({ children }: { children: ReactNode }) {
  const token = useSyncExternalStore<string | null | undefined>(subscribeToken, getToken, getServerToken)
  const ready = token !== undefined
  const user = useMemo(() => token ? userFromToken(token) : null, [token])

  useEffect(() => {
    if (token && !user) clearToken()
  }, [token, user])

  const login = useCallback(async (email: string, password: string) => {
    const { token } = await loginRequest(email, password)
    const parsed = userFromToken(token)
    if (!parsed) throw new Error("Received an invalid token")
    setToken(token)
  }, [])

  const register = useCallback(
    async (email: string, password: string) => {
      await registerRequest(email, password)
      await login(email, password)
    },
    [login],
  )

  const logout = useCallback(() => {
    clearToken()
  }, [])

  useEffect(() => {
    if (!user) return
    const expire = () => {
      if (Date.now() >= user.expiresAt) logout()
    }
    const timer = window.setTimeout(expire, Math.min(Math.max(0, user.expiresAt - Date.now()), 2 ** 31 - 1))
    window.addEventListener("focus", expire)
    document.addEventListener("visibilitychange", expire)
    return () => {
      window.clearTimeout(timer)
      window.removeEventListener("focus", expire)
      document.removeEventListener("visibilitychange", expire)
    }
  }, [user, logout])

  const value = useMemo(
    () => ({ user, ready, login, register, logout }),
    [user, ready, login, register, logout],
  )

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}

export function useAuth() {
  const ctx = useContext(AuthContext)
  if (!ctx) throw new Error("useAuth must be used within AuthProvider")
  return ctx
}
