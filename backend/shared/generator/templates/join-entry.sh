#!/usr/bin/env bash
set -euo pipefail
BUNDLE="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
[[ $# -ge 1 ]] || { printf 'Usage: bash join.sh HOSTNAME [JOIN_CREDENTIALS_FILE]\n' >&2; exit 2; }
host="$1"
shift
exec bash "$BUNDLE/run.sh" "$host" join "$@"
