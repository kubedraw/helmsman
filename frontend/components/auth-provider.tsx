"use client"

import { createContext, useCallback, useContext, useEffect, useMemo, useState, useSyncExternalStore, type ReactNode } from "react"
import { clearSession, getSession, getServerSession, loginRequest, logoutRequest, refreshSession, registerRequest, subscribeSession, watchBrowserSession, type AuthUser } from "@/lib/auth"

interface AuthContextValue {
 user: AuthUser | null
 ready: boolean
 login: (email: string, password: string) => Promise<void>
 register: (email: string, password: string) => Promise<void>
 logout: () => void
}
const AuthContext = createContext<AuthContextValue | null>(null)

export function AuthProvider({ children }: { children: ReactNode }) {
 const session = useSyncExternalStore(subscribeSession, getSession, getServerSession)
 const [error, setError] = useState<string | null>(null)
 const [loggingOut, setLoggingOut] = useState(false)
 const report = useCallback((failure: unknown) => setError(failure instanceof Error ? failure.message : "Session service unavailable"), [])
 useEffect(() => watchBrowserSession(report), [report])
 const login = useCallback(async (email: string, password: string) => { await loginRequest(email, password); setError(null) }, [])
 const register = useCallback(async (email: string, password: string) => { await registerRequest(email, password); await login(email, password) }, [login])
 const logout = useCallback(() => {
  if (loggingOut) return
  setLoggingOut(true)
  void logoutRequest().then(() => setError(null)).catch(report).finally(() => setLoggingOut(false))
 }, [loggingOut, report])
 const user = session?.user ?? null
 useEffect(() => {
  if (!user) return
  const expire = () => { if (Date.now() >= user.expiresAt) clearSession() }
  const timer = window.setTimeout(expire, Math.min(Math.max(0, user.expiresAt - Date.now()), 2 ** 31 - 1))
  return () => window.clearTimeout(timer)
 }, [user])
 const value = useMemo(() => ({ user, ready: session !== undefined, login, register, logout }), [user, session, login, register, logout])
 return <AuthContext.Provider value={value}>
  {error && <div role="alert" className="border border-destructive p-3 text-sm">
   {error} <button type="button" onClick={() => { void refreshSession().then(() => setError(null)).catch(report) }}>Retry session check</button>
  </div>}
  {children}
 </AuthContext.Provider>
}
export function useAuth() {
 const context = useContext(AuthContext)
 if (!context) throw new Error("useAuth must be used within AuthProvider")
 return context
}
