#!/usr/bin/env bash
set -euo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
BUNDLE="$(cd -- "$SCRIPT_DIR/.." && pwd)"
source "$BUNDLE/lib/common.sh"
need_commands openssl
install -d -m 0700 "$BUNDLE/secrets"
if [[ -f "$BUNDLE/secrets/topology.sha256" ]]; then
  [[ "$(cat "$BUNDLE/secrets/topology.sha256")" == "$TOPOLOGY_HASH" ]] ||
    fail "Private PKI exists for another topology revision. Do not regenerate an active cluster's CA."
elif [[ -d "$BUNDLE/secrets/etcd" || -d "$BUNDLE/secrets/registry" ]]; then
  fail "Unmarked PKI directory exists; inspect it before continuing."
fi
printf '%s\n' "$TOPOLOGY_HASH" > "$BUNDLE/secrets/topology.sha256"
verify_key_pair() {
  local key="$1" certificate="$2"
  local key_hash cert_hash
  key_hash="$(openssl pkey -in "$key" -pubout -outform DER | openssl dgst -sha256)"
  cert_hash="$(openssl x509 -in "$certificate" -pubkey -noout | openssl pkey -pubin -outform DER | openssl dgst -sha256)"
  [[ "$key_hash" == "$cert_hash" ]] || fail "Certificate does not match its private key."
}
create_ca() {
  local directory="$1" common_name="$2"
  install -d -m 0700 "$directory"
  if [[ ! -f "$directory/ca.key" && ! -f "$directory/ca.crt" ]]; then
    openssl genrsa -out "$directory/ca.key" 3072 2>/dev/null
    openssl req -x509 -new -sha256 -days 3650 -key "$directory/ca.key" -subj "/CN=$common_name" \
      -addext "basicConstraints=critical,CA:TRUE" -addext "keyUsage=critical,keyCertSign,cRLSign" -out "$directory/ca.crt"
  fi
  [[ -f "$directory/ca.key" && -f "$directory/ca.crt" ]] || fail "Incomplete existing CA."
  verify_key_pair "$directory/ca.key" "$directory/ca.crt"
  chmod 0600 "$directory/ca.key"
  openssl x509 -in "$directory/ca.crt" -checkend 86400 -noout >/dev/null || fail "CA expires too soon."
}
sign_certificate() {
  local ca="$1" output="$2" common_name="$3" extensions="$4"
  install -d -m 0700 "$(dirname -- "$output")"
  if [[ ! -f "$output.key" && ! -f "$output.crt" ]]; then
    openssl genrsa -out "$output.key" 3072 2>/dev/null
    openssl req -new -key "$output.key" -subj "/CN=$common_name" -out "$output.csr"
    openssl x509 -req -sha256 -days 365 -in "$output.csr" -CA "$ca/ca.crt" -CAkey "$ca/ca.key" \
      -set_serial "0x$(openssl rand -hex 16)" -extfile "$extensions" -out "$output.crt" 2>/dev/null
    rm -f -- "$output.csr"
  fi
  [[ -f "$output.key" && -f "$output.crt" ]] || fail "Incomplete existing certificate."
  verify_key_pair "$output.key" "$output.crt"
  openssl verify -CAfile "$ca/ca.crt" "$output.crt" >/dev/null
  openssl x509 -in "$output.crt" -checkend 86400 -noout >/dev/null || fail "Certificate expires too soon."
  chmod 0600 "$output.key"
  chmod 0644 "$output.crt"
}
{{if .EtcdHosts}}
create_ca "$BUNDLE/secrets/etcd/authority" "Helmsman etcd CA"
sign_certificate "$BUNDLE/secrets/etcd/authority" "$BUNDLE/secrets/etcd/client/client" "kube-apiserver-etcd-client" "$BUNDLE/pki/etcd/client.ext"
cp "$BUNDLE/secrets/etcd/authority/ca.crt" "$BUNDLE/secrets/etcd/client/ca.crt"
{{range .EtcdHosts}}
directory="$BUNDLE/secrets/etcd/members/{{.Key}}"
install -d -m 0700 "$directory"
sign_certificate "$BUNDLE/secrets/etcd/authority" "$directory/server" {{q .Name}} "$BUNDLE/pki/etcd/{{.Key}}-server.ext"
sign_certificate "$BUNDLE/secrets/etcd/authority" "$directory/peer" {{q .Name}} "$BUNDLE/pki/etcd/{{.Key}}-peer.ext"
sign_certificate "$BUNDLE/secrets/etcd/authority" "$directory/healthcheck-client" "kube-etcd-healthcheck-client" "$BUNDLE/pki/etcd/client.ext"
cp "$BUNDLE/secrets/etcd/authority/ca.crt" "$directory/ca.crt"
{{end}}{{end}}
{{if .Registry}}
create_ca "$BUNDLE/secrets/registry/authority" "Helmsman registry CA"
sign_certificate "$BUNDLE/secrets/registry/authority" "$BUNDLE/secrets/registry/tls" {{q .RegistryHost}} "$BUNDLE/pki/registry.ext"
cp "$BUNDLE/secrets/registry/authority/ca.crt" "$BUNDLE/secrets/registry/ca.crt"
if [[ ! -f "$BUNDLE/secrets/registry/admin-password" ]]; then password="$(openssl rand -hex 24)"; printf '%s' "$password" > "$BUNDLE/secrets/registry/admin-password"; fi
chmod 0600 "$BUNDLE/secrets/registry/admin-password"
{{end}}
{{if .Monitoring}}
install -d -m 0700 "$BUNDLE/secrets/monitoring"
if [[ ! -f "$BUNDLE/secrets/monitoring/admin-password" ]]; then password="$(openssl rand -hex 24)"; printf '%s' "$password" > "$BUNDLE/secrets/monitoring/admin-password"; fi
chmod 0600 "$BUNDLE/secrets/monitoring/admin-password"
{{end}}
printf 'PKI generated under secrets/. Keep CA private keys on this operator machine; copy only each target host required files.\n'
