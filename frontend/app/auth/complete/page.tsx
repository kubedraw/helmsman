"use client"
import { useEffect } from "react"
import { useRouter } from "next/navigation"
import { setToken, userFromToken } from "@/lib/auth"

export default function CompleteLogin() {
 const router = useRouter()
 useEffect(() => {
  const raw = new URLSearchParams(window.location.hash.slice(1)).get("token")
  window.history.replaceState(null, "", window.location.pathname)
  if (!raw || !userFromToken(raw)) { router.replace("/"); return }
  setToken(raw)
  router.replace("/")
 }, [router])
 return <main className="p-8">Завершение входа…</main>
}
