"use client"

import { AuthProvider, useAuth } from "@/components/auth-provider"
import { AuthScreen } from "@/components/auth-screen"
import { Designer } from "@/components/designer"
import { Hexagon } from "lucide-react"

export default function Page() {
  return (
    <AuthProvider>
      <AppShell />
    </AuthProvider>
  )
}

function AppShell() {
  const { user, ready } = useAuth()

  if (!ready) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-background">
        <div className="flex flex-col items-center gap-3 text-muted-foreground">
          <div className="flex size-10 items-center justify-center rounded-xl bg-primary/15 text-primary">
            <Hexagon className="size-5 animate-pulse" />
          </div>
          <p className="font-mono text-xs uppercase tracking-wider">Loading…</p>
        </div>
      </div>
    )
  }

  if (!user) return <AuthScreen />
  return <Designer key={user.id + ":" + user.role} user={user} />
}
