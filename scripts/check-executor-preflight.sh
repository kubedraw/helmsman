#!/usr/bin/env bash
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
root=$(pwd -W 2>/dev/null || pwd)
version=$(awk '$1 == "toolchain" {sub(/^go/, "", $2); print $2}' backend/executor/go.mod)
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]

# Only this disposable container may receive the filesystem fixtures.
MSYS_NO_PATHCONV=1 docker run --rm --network none -i \
    --mount "type=bind,source=$root,target=/workspace,readonly" \
    "golang:$version" bash -s <<'TEST'
set -euo pipefail
script=/workspace/backend/executor/remote/control/preflight.sh
bash -n "$script"

expect() {
    local expected=$1 actual
    shift
    actual=$(/bin/bash "$script" "$@")
    if [[ "$actual" != "$expected" ]]; then
        printf 'Expected %s, got %s\n' "$expected" "$actual" >&2
        exit 1
    fi
}

fixture=/tmp/preflight-fixture
if [[ ! -d /run/systemd/system ]]; then
    expect systemd 10.0.0.1 ""
fi
mkdir -p /run/systemd/system "$fixture/bin" "$fixture/empty" /etc/kubernetes
cat > "$fixture/bin/ip" <<'IP'
#!/bin/sh
printf '2: fixture0 inet 10.0.0.1/24 scope global fixture0\n'
IP
chmod +x "$fixture/bin/ip"
export PATH="$fixture/bin:$PATH"

PATH=/nonexistent expect commands 10.0.0.1 ""
expect verified 10.0.0.1 ""
expect verified 10.0.0.1 "$fixture/empty"
expect ip 10.0.0.2 ""

touch "$fixture/empty/previous-data"
expect etcd_data 10.0.0.1 "$fixture/empty"
rm -- "$fixture/empty/previous-data"
ln -s "$fixture/empty" "$fixture/linked"
expect etcd_directory 10.0.0.1 "$fixture/linked"
expect etcd_directory 10.0.0.1 "$fixture/linked/missing"
touch "$fixture/file"
expect etcd_directory 10.0.0.1 "$fixture/file"

ln -s "$fixture/missing" /etc/kubernetes/admin.conf
expect existing_installation 10.0.0.1 ""
rm -- /etc/kubernetes/admin.conf

cat > "$fixture/bin/find" <<'FIND'
#!/bin/sh
exit 13
FIND
chmod +x "$fixture/bin/find"
expect etcd_directory 10.0.0.1 "$fixture/empty"
printf 'Host preflight script: all fixture checks passed\n'
TEST
