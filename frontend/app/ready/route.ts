export const dynamic = "force-dynamic"
export async function GET() {
 try { const backend = process.env.HELMSMAN_API_URL ?? "http://localhost:8000"; const response = await fetch(new URL("/ready", backend), { signal: AbortSignal.timeout(2000), cache: "no-store", redirect: "manual" }); if (response.ok) return Response.json({ status: "ready" }) } catch {}
 return Response.json({ status: "unavailable" }, { status: 503 })
}
