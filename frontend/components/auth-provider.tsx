"use client"

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from "react"
import {
  clearToken,
  getToken,
  loginRequest,
  registerRequest,
  setToken,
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
  const [user, setUser] = useState<AuthUser | null>(null)
  const [ready, setReady] = useState(false)

  useEffect(() => {
    const token = getToken()
    if (token) {
      const parsed = userFromToken(token)
      if (parsed) setUser(parsed)
      else clearToken()
    }
    setReady(true)
  }, [])

  const login = useCallback(async (email: string, password: string) => {
    const { token } = await loginRequest(email, password)
    const parsed = userFromToken(token)
    if (!parsed) throw new Error("Received an invalid token")
    setToken(token)
    setUser(parsed)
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
    setUser(null)
  }, [])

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
