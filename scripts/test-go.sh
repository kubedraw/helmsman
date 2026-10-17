#!/usr/bin/env bash
set -euo pipefail
mode="${1:-unit}"
case "$mode" in
  unit) arguments=(test -v ./...) ;;
  integration)
    : "${HELMSMAN_TEST_DATABASE_URL:?Integration tests require PostgreSQL}"
    arguments=(test -v -race -tags=integration ./...)
    ;;
  *) printf 'Unknown test mode: %s\n' "$mode" >&2; exit 2 ;;
esac
script_directory="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
repository="$(cd "$script_directory/.." && pwd)"
cd "$repository"
report_directory="$repository/tmp/test-reports/$mode"
mkdir -p "$report_directory"
command -v go-junit-report >/dev/null
result=0
for module in backend/* cli; do
  [[ -f "$module/go.mod" ]] || continue
  name="${module//\//-}"
  log="$report_directory/$name.log"
  report="$report_directory/$name.xml"
  test_result=0
  (cd "$module" && go "${arguments[@]}") >"$log" 2>&1 || test_result=$?
  cat "$log"
  report_result=0
  go-junit-report -in "$log" -out "$report" || report_result=$?
  if (( test_result != 0 || report_result != 0 )); then
    printf '%s failed: tests=%s report=%s\n' "$module" "$test_result" "$report_result" >&2
    result=1
  fi
done
exit "$result"
