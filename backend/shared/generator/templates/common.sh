#!/usr/bin/env bash
set -euo pipefail
umask 077
TOPOLOGY_HASH={{q .Hash}}

fail() { printf '%s\n' "$*" >&2; exit 1; }
need_root() { [[ "$EUID" -eq 0 ]] || fail "Run this host action with sudo."; }
need_commands() { for command in "$@"; do command -v "$command" >/dev/null || fail "Missing command: $command"; done; }
check_host() {
  local address="$1"
  ip -o -4 addr show | awk '{print $4}' | cut -d/ -f1 | grep -Fx -- "$address" >/dev/null ||
    fail "This host does not have the declared address $address."
}
check_marker() {
  if [[ -f /var/lib/helmsman/topology.sha256 ]]; then
    [[ "$(cat /var/lib/helmsman/topology.sha256)" == "$TOPOLOGY_HASH" ]] ||
      fail "This host belongs to another generated revision. Automatic upgrades and reset are not supported."
  elif [[ -f /etc/kubernetes/kubelet.conf || -f /etc/kubernetes/admin.conf ]]; then
    fail "An existing Kubernetes installation was found. Refusing to overwrite it."
  fi
}
require_prepared() {
  need_root
  check_marker
  [[ -f /var/lib/helmsman/topology.sha256 ]] || fail "Run the prepare action for this host first."
  need_commands kubeadm openssl
}
read_join_credentials() {
  local file="$1" control_plane="$2" key value
  [[ -f "$file" && ! -L "$file" ]] || fail "A regular join credentials file is required."
  [[ "$(stat -c '%a' "$file")" == 600 ]] || fail "Join credentials must have mode 0600."
  [[ "$(stat -c '%u' "$file")" == "$EUID" ]] || fail "Join credentials must belong to the current user."
  TOKEN="" CA_HASH="" CERTIFICATE_KEY="" CREDENTIALS_HASH=""
  local seen=":"
  while IFS='=' read -r key value || [[ -n "$key" ]]; do
    [[ -z "$key$value" ]] && continue
    [[ "$seen" != *":$key:"* ]] || fail "Duplicate credentials field."
    seen+="$key:"
    case "$key" in
      TOKEN) TOKEN="$value" ;;
      CA_HASH) CA_HASH="$value" ;;
      CERTIFICATE_KEY) CERTIFICATE_KEY="$value" ;;
      TOPOLOGY_HASH) CREDENTIALS_HASH="$value" ;;
      *) fail "Unknown credentials field." ;;
    esac
  done < "$file"
  [[ "$CREDENTIALS_HASH" == "$TOPOLOGY_HASH" ]] || fail "Credentials belong to another topology revision."
  [[ "$TOKEN" =~ ^[a-z0-9]{6}\.[a-z0-9]{16}$ ]] || fail "Invalid bootstrap token."
  [[ "$CA_HASH" =~ ^sha256:[a-f0-9]{64}$ ]] || fail "Invalid CA public-key hash."
  if [[ "$control_plane" == 1 ]]; then
    [[ "$CERTIFICATE_KEY" =~ ^[a-f0-9]{64}$ ]] || fail "A valid control-plane certificate key is required."
  fi
}
install_external_etcd_client() {
  local source="$BUNDLE/secrets/etcd/client"
  [[ -f "$source/ca.crt" && -f "$source/client.crt" && -f "$source/client.key" ]] ||
    fail "Generate and securely copy the external etcd client certificate files first."
  openssl verify -CAfile "$source/ca.crt" "$source/client.crt" >/dev/null
  install -d -m 0700 /etc/kubernetes/pki/etcd
  install -m 0644 "$source/ca.crt" /etc/kubernetes/pki/etcd/ca.crt
  install -m 0644 "$source/client.crt" /etc/kubernetes/pki/apiserver-etcd-client.crt
  install -m 0600 "$source/client.key" /etc/kubernetes/pki/apiserver-etcd-client.key
}
download_file() {
  local temporary
  temporary="$(mktemp "$2.part.XXXXXX")"
  if curl --connect-timeout 15 --max-time 300 --retry 3 --retry-delay 1 --retry-all-errors --retry-max-time 900 --fail --show-error --silent --location --proto '=https' --proto-redir '=https' --tlsv1.2 "$1" --output "$temporary"; then
    mv -f -- "$temporary" "$2"
  else
    local status=$?
    rm -f -- "$temporary"
    return "$status"
  fi
}

require_empty_directory() {
  local directory="$1"
  [[ ! -L "$directory" ]] || fail "Etcd data directory must not be a symbolic link."
  if [[ -e "$directory" ]]; then
    [[ -d "$directory" ]] || fail "Etcd data path is not a directory."
    [[ -z "$(find "$directory" -mindepth 1 -maxdepth 1 -print -quit)" ]] ||
      fail "Etcd data directory is not empty. This installer never replaces existing data."
  fi
}
