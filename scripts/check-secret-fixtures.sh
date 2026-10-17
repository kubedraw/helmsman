#!/usr/bin/env bash
set -euo pipefail
script_directory="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
repository="$(cd "$script_directory/.." && pwd)"
fixture="$(mktemp -d)"
mkdir -p "$fixture/backend/executor/remote"
file="$fixture/backend/executor/remote/redactor_test.go"
trap 'rm -f -- "$file"; rmdir -- "$fixture/backend/executor/remote" "$fixture/backend/executor" "$fixture/backend" "$fixture"' EXIT
printf 'token := "%s.%s"\n' 'abcdef' '0123456789abcdef' > "$file"
(cd "$fixture" && gitleaks dir . --config "$repository/.gitleaks.toml" --redact --no-banner >/dev/null 2>&1)
# A different credential in that same allowed path must still be detected.
printf 'token := "%s%s"\n' 'ghp_' '7NKqXm2wF90bL3zA6YdP4VtHu5CeS8jRG1xo' >> "$file"
result=0
(cd "$fixture" && gitleaks dir . --config "$repository/.gitleaks.toml" --redact --no-banner >/dev/null 2>&1) || result=$?
if (( result != 1 )); then
  printf 'Secret fixture allowlist hid a different credential (exit %s)\n' "$result" >&2
  exit 1
fi
# Another generic credential in the same rule must also remain visible.
printf 'token := "%s.%s"\n' 'fedcba' '83e7a9124bc65f0d' > "$file"
result=0
(cd "$fixture" && gitleaks dir . --config "$repository/.gitleaks.toml" --redact --no-banner >/dev/null 2>&1) || result=$?
if (( result != 1 )); then
  printf 'Secret fixture allowlist hid a generic credential (exit %s)\n' "$result" >&2
  exit 1
fi
printf 'Gitleaks: fake fixture allowed, different credentials detected\n'
