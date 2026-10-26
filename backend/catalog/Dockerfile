FROM golang:1.27.3-alpine AS builder
WORKDIR /src/catalog
COPY backend/shared /src/shared
COPY backend/catalog/go.mod backend/catalog/go.sum ./
RUN go mod download
COPY backend/catalog/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/service . && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/healthcheck github.com/kubedraw/helmsman/backend/shared/cmd/healthcheck
FROM gcr.io/distroless/static-debian13:nonroot
WORKDIR /app
COPY --from=builder --chown=65532:65532 /out/ /app/
USER 65532:65532
ENV PORT=8085
EXPOSE 8085
HEALTHCHECK --interval=15s --timeout=4s --start-period=120s --retries=3 CMD ["/app/healthcheck"]
ENTRYPOINT ["/app/service"]
