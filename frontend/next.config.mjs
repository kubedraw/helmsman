import { fileURLToPath } from "node:url"
const nextConfig = {
 output: "standalone",
 outputFileTracingRoot: fileURLToPath(new URL(".", import.meta.url)),
 images: { unoptimized: true },
}
export default nextConfig
