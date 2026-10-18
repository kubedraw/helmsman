#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname -- "${BASH_SOURCE[0]}")"
umask 077
mkdir -p secrets
chmod 700 secrets
for name in jwt_secret db_password; do
  if [[ ! -s "secrets/$name" ]]; then
    if [[ -e "secrets/$name" ]]; then chmod 600 "secrets/$name"; fi
    openssl rand -hex 32 > "secrets/$name"
  fi
  # Compose file secrets keep source modes; uid 65532 must read the mounted file.
  # Host access is restricted by the private 0700 parent directory.
  chmod 444 "secrets/$name"
done
printf 'Local secret files prepared. Existing secrets preserved.\n'
