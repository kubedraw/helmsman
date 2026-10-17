FROM node:25-bookworm-slim AS builder
ENV NEXT_TELEMETRY_DISABLED=1
WORKDIR /src/frontend
RUN corepack enable && corepack prepare pnpm@11.20.0 --activate
COPY frontend/package.json frontend/pnpm-lock.yaml frontend/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY frontend/ ./
RUN pnpm build
FROM gcr.io/distroless/nodejs24-debian13:nonroot
WORKDIR /app
ENV NODE_ENV=production NEXT_TELEMETRY_DISABLED=1 HOSTNAME=0.0.0.0 PORT=3000
COPY --from=builder --chown=65532:65532 /src/frontend/.next/standalone/ ./
COPY --from=builder --chown=65532:65532 /src/frontend/.next/static/ ./.next/static/
COPY --from=builder --chown=65532:65532 /src/frontend/public/ ./public/
USER 65532:65532
EXPOSE 3000
HEALTHCHECK --interval=10s --timeout=4s --start-period=30s --retries=3 CMD ["/nodejs/bin/node", "-e", "fetch('http://127.0.0.1:3000/ready').then(r=>process.exit(r.ok?0:1)).catch(()=>process.exit(1))"]
CMD ["/app/server.js"]
