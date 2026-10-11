"use client"

import { useEffect, useState, type FormEvent, type ReactNode } from "react"
import { Hexagon, Loader2, Lock, Mail, ArrowRight } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { useAuth } from "@/components/auth-provider"
import { cn } from "@/lib/utils"
import { API_BASE, requestJSON } from "@/lib/http"

type Mode = "login" | "register"

export function AuthScreen() {
  const { login, register } = useAuth()
  const [mode, setMode] = useState<Mode>("login")
  const [email, setEmail] = useState("")
  const [password, setPassword] = useState("")
  const [confirm, setConfirm] = useState("")
  const [error, setError] = useState<string | null>(null)
  const [pending, setPending] = useState(false)
  const [oidc, setOidc] = useState(false)
  useEffect(() => {
    let active = true
    requestJSON<{ oidc: boolean }>("/api/v1/auth/providers").then((value) => {
      if (active) setOidc(value.oidc === true)
    }).catch(() => { if (active) setOidc(false) })
    return () => { active = false }
  }, [])

  async function onSubmit(e: FormEvent) {
    e.preventDefault()
    setError(null)

    if (!email.trim() || !password) {
      setError("Email and password are required.")
      return
    }
    if (mode === "register" && password !== confirm) {
      setError("Passwords do not match.")
      return
    }
    if (mode === "register" && password.length < 10) {
      setError("Password must be at least 10 characters.")
      return
    }

    setPending(true)
    try {
      if (mode === "login") await login(email.trim(), password)
      else await register(email.trim(), password)
    } catch (err) {
      setError(err instanceof Error ? err.message : "Something went wrong")
    } finally {
      setPending(false)
    }
  }

  return (
    <div className="relative flex min-h-screen w-full items-center justify-center overflow-hidden bg-background px-4">
      <div
        aria-hidden
        className="pointer-events-none absolute inset-0 opacity-[0.35]"
        style={{
          backgroundImage:
            "radial-gradient(circle at 1px 1px, var(--border) 1px, transparent 0)",
          backgroundSize: "22px 22px",
        }}
      />
      <div
        aria-hidden
        className="pointer-events-none absolute -left-24 top-[-10%] size-[420px] rounded-full bg-primary/15 blur-3xl"
        style={{ animation: "auth-drift 12s ease-in-out infinite" }}
      />
      <div
        aria-hidden
        className="pointer-events-none absolute -right-16 bottom-[-8%] size-[380px] rounded-full bg-[var(--info)]/12 blur-3xl"
        style={{ animation: "auth-drift 14s ease-in-out infinite reverse" }}
      />

      <div
        className="relative z-10 w-full max-w-[400px]"
        style={{ animation: "auth-enter 0.55s cubic-bezier(0.22, 1, 0.36, 1) both" }}
      >
        <div className="mb-8 flex flex-col items-center text-center">
          <div className="mb-4 flex size-12 items-center justify-center rounded-xl bg-primary text-primary-foreground shadow-[0_0_40px_oklch(0.72_0.16_195/0.25)]">
            <Hexagon className="size-6" />
          </div>
          <h1 className="text-2xl font-semibold tracking-tight">Helmsman</h1>
          <p className="mt-1.5 max-w-[28ch] text-sm text-muted-foreground text-pretty">
            Sign in to design and provision your Kubernetes clusters.
          </p>
        </div>

        <div className="rounded-2xl border border-border bg-card/80 p-6 shadow-[0_24px_80px_oklch(0_0_0/0.45)] backdrop-blur-md">
          <div className="mb-5 grid grid-cols-2 gap-1 rounded-lg bg-muted/60 p-1">
            <ModeTab
              active={mode === "login"}
              onClick={() => {
                setMode("login")
                setError(null)
              }}
            >
              Sign in
            </ModeTab>
            <ModeTab
              active={mode === "register"}
              onClick={() => {
                setMode("register")
                setError(null)
              }}
            >
              Create account
            </ModeTab>
          </div>

          {oidc && <Button type="button" variant="outline" className="mb-4 w-full"
            onClick={() => window.location.assign(API_BASE + "/auth/oidc/login")}>Войти через SSO</Button>}
          <form onSubmit={onSubmit} className="flex flex-col gap-4">
            <Field
              id="email"
              label="Email"
              icon={Mail}
              type="email"
              autoComplete="email"
              placeholder="you@company.com"
              value={email}
              onChange={setEmail}
            />
            <Field
              id="password"
              label="Password"
              icon={Lock}
              type="password"
              autoComplete={mode === "login" ? "current-password" : "new-password"}
              placeholder="••••••••"
              value={password}
              onChange={setPassword}
            />
            {mode === "register" ? (
              <Field
                id="confirm"
                label="Confirm password"
                icon={Lock}
                type="password"
                autoComplete="new-password"
                placeholder="••••••••"
                value={confirm}
                onChange={setConfirm}
              />
            ) : null}

            {error ? (
              <p
                role="alert"
                className="rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive"
              >
                {error}
              </p>
            ) : null}

            <Button type="submit" disabled={pending} size="lg" className="mt-1 h-10 w-full gap-2 font-medium">
              {pending ? <Loader2 className="size-4 animate-spin" /> : <ArrowRight className="size-4" />}
              {pending ? "Please wait…" : mode === "login" ? "Enter designer" : "Create & enter"}
            </Button>
          </form>
        </div>

        <p className="mt-5 text-center font-mono text-[10px] uppercase tracking-wider text-muted-foreground">
          Sign in to manage your projects
        </p>
      </div>
    </div>
  )
}

function ModeTab({
  active,
  onClick,
  children,
}: {
  active: boolean
  onClick: () => void
  children: ReactNode
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={cn(
        "rounded-md px-3 py-2 text-sm font-medium transition-colors",
        active
          ? "bg-background text-foreground shadow-sm"
          : "text-muted-foreground hover:text-foreground",
      )}
    >
      {children}
    </button>
  )
}

function Field({
  id,
  label,
  icon: Icon,
  type,
  value,
  onChange,
  placeholder,
  autoComplete,
}: {
  id: string
  label: string
  icon: typeof Mail
  type: string
  value: string
  onChange: (v: string) => void
  placeholder?: string
  autoComplete?: string
}) {
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={id} className="text-xs text-muted-foreground">
        {label}
      </Label>
      <div className="relative">
        <Icon className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
        <Input
          id={id}
          type={type}
          value={value}
          autoComplete={autoComplete}
          placeholder={placeholder}
          onChange={(e) => onChange(e.target.value)}
          className="h-10 pl-9"
        />
      </div>
    </div>
  )
}
