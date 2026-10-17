#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname -- "${BASH_SOURCE[0]}")/.."
repository="${IMAGE_REPOSITORY:-ghcr.io/kubedraw/helmsman}"
tag="${IMAGE_TAG:?Set IMAGE_TAG to a version or Git commit SHA}"
for service in auth storage topology provisioner executor catalog api-gateway; do
  docker build -f "backend/$service/Dockerfile" -t "$repository-$service:$tag" .
done
docker build -f frontend/Dockerfile -t "$repository-frontend:$tag" .
docker build -f backend/shared/Dockerfile.migrate -t "$repository-migrate:$tag" .
