#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname -- "${BASH_SOURCE[0]}")"
umask 077
mkdir -p secrets
for name in jwt_secret db_password; do
  if [[ ! -s "secrets/$name" ]]; then openssl rand -hex 32 > "secrets/$name"; fi
  chmod 600 "secrets/$name"
done
printf 'Local secret files prepared. Existing secrets preserved.\n'
