FROM golang:1.27.2-alpine AS builder
WORKDIR /app
COPY backend/provisioner/go.mod ./
COPY backend/shared ../shared
RUN go mod tidy
COPY backend/provisioner/ .
RUN go build -o provisioner .

FROM alpine:latest
WORKDIR /root/
COPY --from=builder /app/provisioner .
EXPOSE 8083
CMD ["./provisioner"]
