/** @type {import('next').NextConfig} */
const nextConfig = {
  images: { unoptimized: true },
  async rewrites() {
    const backend = (process.env.HELMSMAN_API_URL || "http://localhost:8000").replace(/\/+$/, "")
    return [{ source: "/api/v1/:path*", destination: backend + "/api/v1/:path*" }]
  },
}

export default nextConfig
