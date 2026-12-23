#!/usr/bin/env bash
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
root=$(pwd -W 2>/dev/null || pwd)
version=$(awk '$1 == "toolchain" {sub(/^go/, "", $2); print $2}' backend/executor/go.mod)
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]

MSYS_NO_PATHCONV=1 docker run --rm --network none -i \
    --mount "type=bind,source=$root,target=/workspace,readonly" \
    "golang:$version" bash -s <<'TEST'
set -euo pipefail
source_control=/workspace/backend/executor/remote/control
control=/tmp/termination-controls
job=00000000-0000-4000-8000-000000000001
base=/var/lib/helmsman/jobs/$job
install -d -m 0700 "$base" "$base/bundle" "$control" /tmp/termination-fixture
for name in run stop; do
    cat "$source_control/workspace.sh" "$source_control/$name.sh" > "$control/$name.sh"
done
bash -n "$control/run.sh"
bash -n "$control/stop.sh"

expect_run() {
    local expected=$1 status=0 output
    shift
    output=$(timeout 15s bash "$control/run.sh" "$job" "$@" 2>&1) || status=$?
    if [[ "$status" != "$expected" ]]; then
        printf 'Expected run status %s, got %s\n%s\n' "$expected" "$status" "$output" >&2
        exit 1
    fi
}

printf 'exit 0\n' > "$base/bundle/success.sh"
printf 'exit 7\n' > "$base/bundle/failure.sh"
printf 'sleep 60 &\nchild=$!\ntouch slow-started\nwait "$child"\n' > "$base/bundle/slow.sh"
expect_run 0 success success.sh
[[ $(bash "$control/stop.sh" "$job" success) == 'STOPPED 0' ]]
expect_run 7 failure failure.sh
[[ $(bash "$control/stop.sh" "$job" failure) == 'STOPPED 7' ]]

# A sticky cancellation prevents a subsequent command from even starting.
[[ $(bash "$control/stop.sh" "$job" before) == STOPPED ]]
expect_run 75 before success.sh

# Exercise a real process group and verify that repeat cancellation is safe.
timeout 25s bash "$control/run.sh" "$job" cancel slow.sh &
wrapper=$!
for _ in {1..100}; do
    [[ -f "$base/bundle/slow-started" ]] && break
    sleep 0.05
done
[[ -f "$base/bundle/slow-started" ]]
stopped=$(bash "$control/stop.sh" "$job" cancel)
[[ "$stopped" == STOPPED || "$stopped" == 'STOPPED 143' ]]
status=0
wait "$wrapper" || status=$?
[[ "$status" != 0 && "$status" != 124 ]]
stopped=$(bash "$control/stop.sh" "$job" cancel)
[[ "$stopped" == STOPPED || "$stopped" == 'STOPPED 143' ]]

# An unavailable or malformed process listing must never create a completion
# marker or result in a positive stop response.
cat > /tmp/termination-fixture/ps <<'PS'
#!/bin/sh
case "$PS_FIXTURE" in
    failure) printf '1 1 S\n'; exit 9 ;;
    empty) exit 0 ;;
    malformed) printf 'not a process\n' ;;
esac
PS
chmod +x /tmp/termination-fixture/ps
for mode in failure empty malformed; do
    step="ps-$mode"
    PATH="/tmp/termination-fixture:$PATH" PS_FIXTURE="$mode" expect_run 76 "$step" success.sh
    [[ ! -e "$base/control/$step/exit" ]]
    status=0
    stopped=$(PATH="/tmp/termination-fixture:$PATH" PS_FIXTURE="$mode" bash "$control/stop.sh" "$job" "$step") || status=$?
    [[ "$status" == 3 && -z "$stopped" ]]
    [[ $(bash "$control/stop.sh" "$job" "$step") == STOPPED ]]
done
printf 'Executor process termination: all fixture checks passed\n'
TEST
