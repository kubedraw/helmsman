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
control=/workspace/backend/executor/remote/control
fixture=/tmp/workspace-fixture
jobs=/var/lib/helmsman/jobs
job=00000000-0000-4000-8000-000000000001
linked_job=00000000-0000-4000-8000-000000000002
unsafe_job=00000000-0000-4000-8000-000000000003
bundle="$jobs/$job/bundle"

operate() {
    local name="$1" script
    shift
    script=$(cat "$control/workspace.sh" "$control/$name.sh")
    /bin/bash -c "$script" helmsman "$@"
}
reject() {
    if "$@" >/dev/null 2>&1; then
        printf 'Unsafe operation succeeded: %s\n' "$1" >&2
        exit 1
    fi
}

install -d -m 0700 "$fixture/input/secrets" "$fixture/input/state" "$fixture/outside"
printf 'original\n' > "$fixture/input/secrets/key"
printf 'join-fixture\n' > "$fixture/input/state/join.env"
printf 'exit 0\n' > "$fixture/input/public.sh"
printf 'outside-fixture\n' > "$fixture/outside/key"
chmod 0600 "$fixture/input/secrets/key" "$fixture/input/state/join.env" "$fixture/outside/key"
chmod 0700 "$fixture/input/public.sh"
tar -C "$fixture/input" -cf "$fixture/first.tar" public.sh secrets/key
tar -C "$fixture/input" -cf "$fixture/join.tar" state/join.env

# An absent workspace cannot confirm that an interrupted upload is finished.
reject operate cleanup-secrets "$job"
[[ ! -e "$jobs/$job" ]]
operate upload "$job" < "$fixture/first.tar"
[[ $(stat -c '%u:%a' "$jobs/$job") == '0:700' ]]
[[ $(stat -c '%u:%a' "$bundle") == '0:700' ]]
[[ $(operate read-secret "$job" secrets/key) == original ]]
operate upload "$job" < "$fixture/join.tar"
[[ $(operate read-secret "$job" state/join.env) == join-fixture ]]
operate run "$job" fixture public.sh
[[ $(operate stop "$job" fixture) == 'STOPPED 0' ]]

# A second archive may add files, but may not overwrite existing artifacts.
printf 'replacement\n' > "$fixture/input/secrets/key"
tar -C "$fixture/input" -cf "$fixture/replace.tar" secrets/key
reject operate upload "$job" < "$fixture/replace.tar"
[[ $(operate read-secret "$job" secrets/key) == original ]]

# A hard link or writable file cannot be used to leak or modify outside data.
ln "$fixture/outside/key" "$bundle/secrets/hardlink"
reject operate read-secret "$job" secrets/hardlink
reject operate upload "$job" < "$fixture/replace.tar"
reject operate cleanup-secrets "$job"
unlink "$bundle/secrets/hardlink"
chmod 0644 "$bundle/secrets/key"
reject operate read-secret "$job" secrets/key
chmod 0600 "$bundle/secrets/key"
chmod 0777 "$bundle/secrets"
reject operate upload "$job" < "$fixture/replace.tar"
chmod 0700 "$bundle/secrets"

# A bundle subtree or a complete job directory may not redirect operations.
mv "$bundle/secrets" "$bundle/original-secrets"
ln -s "$fixture/outside" "$bundle/secrets"
reject operate read-secret "$job" secrets/key
reject operate upload "$job" < "$fixture/replace.tar"
reject operate cleanup-secrets "$job"
unlink "$bundle/secrets"
mv "$bundle/original-secrets" "$bundle/secrets"

ln -s "$fixture/outside" "$jobs/$linked_job"
reject operate upload "$linked_job" < "$fixture/first.tar"
reject operate read-secret "$linked_job" secrets/key
reject operate cleanup-secrets "$linked_job"
reject operate run "$linked_job" fixture public.sh
reject operate stop "$linked_job" fixture
[[ ! -e "$fixture/outside/bundle" && ! -e "$fixture/outside/control" ]]

mkdir -m 0777 "$jobs/$unsafe_job"
reject operate upload "$unsafe_job" < "$fixture/first.tar"
reject operate cleanup-secrets "$unsafe_job"
chmod 0777 "$jobs"
reject operate upload "$job" < "$fixture/replace.tar"
reject operate stop "$job" new-step
chmod 0700 "$jobs"
[[ $(cat "$fixture/outside/key") == outside-fixture ]]

operate cleanup-secrets "$job"
[[ ! -e "$bundle/secrets" && ! -e "$bundle/state" && -f "$bundle/public.sh" ]]
operate cleanup-secrets "$job"
printf 'Executor workspace: all fixture checks passed\n'
TEST
