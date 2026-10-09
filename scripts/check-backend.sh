#!/usr/bin/env bash
set -euo pipefail

check="${1:-test}"
case "$check" in
  build) arguments=(build ./...) ;;
  test) arguments=(test -v -race ./...) ;;
  vet) arguments=(vet ./...) ;;
  *) printf 'Unknown backend check: %s\n' "$check" >&2; exit 2 ;;
esac

script_directory="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd "$script_directory/.."

for directory in backend/*/; do
  if [[ -f "$directory/go.mod" ]]; then
    printf '%s: %s\n' "$check" "$directory"
    (cd "$directory" && go "${arguments[@]}")
  fi
done
