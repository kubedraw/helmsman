import { proxyAPI } from "@/lib/server-proxy"
export const runtime = "nodejs"
export const dynamic = "force-dynamic"
type Context = { params: Promise<{ path: string[] }> }
async function proxy(request: Request, context: Context) { return proxyAPI(request, (await context.params).path) }
export { proxy as GET, proxy as HEAD, proxy as POST, proxy as PUT, proxy as DELETE, proxy as PATCH, proxy as OPTIONS }
