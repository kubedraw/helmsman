"use client"

import { createContext, useContext, useEffect, useState, type ReactNode } from "react"
import { fetchCatalog } from "@/lib/api"
import { prepareCatalog } from "@/lib/catalog"
import { ApiError } from "@/lib/http"
import { Button } from "@/components/ui/button"
import { useAuth } from "@/components/auth-provider"

type CatalogContextValue = ReturnType<typeof prepareCatalog>
const CatalogContext = createContext<CatalogContextValue | null>(null)
export function useCatalog() {
  const catalog = useContext(CatalogContext)
  if (!catalog) throw new Error("Catalog provider is missing.")
  return catalog
}
export function CatalogProvider({ children }: { children: ReactNode }) {
  const { logout } = useAuth()
  const [attempt, setAttempt] = useState(0)
  const [value, setValue] = useState<CatalogContextValue | null>(null)
  const [error, setError] = useState<string | null>(null)
  useEffect(() => {
    const controller = new AbortController()
    fetchCatalog({ signal: controller.signal }).then((catalog) => {
      if (!controller.signal.aborted) setValue(prepareCatalog(catalog))
    }).catch((failure: unknown) => {
      if (controller.signal.aborted) return
      const message = failure instanceof Error ? failure.message : "Could not load the component catalog."
      setError(failure instanceof ApiError && failure.requestId ? message + " (Request: " + failure.requestId + ")" : message)
    })
    return () => controller.abort()
  }, [attempt])
  if (value) return <CatalogContext.Provider value={value}>{children}</CatalogContext.Provider>
  return (
    <main className="flex min-h-screen flex-col items-center justify-center gap-4 bg-background px-6 text-center">
      <h1 className="text-lg font-semibold">Component catalog</h1>
      {error ? <p role="alert" className="max-w-xl text-sm text-destructive">{error}</p> : <p role="status">Loading component catalog…</p>}
      <div className="flex gap-2">
        {error && <Button onClick={() => { setError(null); setAttempt((count) => count + 1) }}>Retry catalog</Button>}
        <Button variant="outline" onClick={logout}>Sign out</Button>
      </div>
    </main>
  )
}
