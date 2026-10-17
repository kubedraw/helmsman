"use client"
import { useEffect } from "react"
import { useRouter } from "next/navigation"
export default function CompleteLogin() {
 const router = useRouter()
 useEffect(() => {
  window.history.replaceState(null, "", window.location.pathname)
  router.replace("/")
 }, [router])
 return <main className="p-8">Завершение входа…</main>
}
