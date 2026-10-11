#!/usr/bin/env bash
set -euo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
BUNDLE="$(cd -- "$SCRIPT_DIR/../.." && pwd)"
source "$BUNDLE/lib/common.sh"
require_prepared
check_host {{q .Host.IP}}
[[ -f /etc/kubernetes/admin.conf ]] || fail "Initialize the bootstrap control-plane first."
TOKEN="$(kubeadm token create --ttl 2h)"
CA_HASH="sha256:$(openssl x509 -pubkey -in /etc/kubernetes/pki/ca.crt -noout | openssl pkey -pubin -outform DER | openssl dgst -sha256 -hex | awk '{print $NF}')"
CERTIFICATE_KEY=""
{{if .HA}}
CERTIFICATE_KEY="$(kubeadm certs certificate-key)"
kubeadm init phase upload-certs --upload-certs --certificate-key "$CERTIFICATE_KEY" --skip-certificate-key-print --config "$SCRIPT_DIR/kubeadm-init.yaml"
{{end}}
[[ "$TOKEN" =~ ^[a-z0-9]{6}\.[a-z0-9]{16}$ && "$CA_HASH" =~ ^sha256:[a-f0-9]{64}$ ]] || fail "Unable to produce valid bootstrap credentials."
install -d -m 0700 "$BUNDLE/state"
temporary="$(mktemp "$BUNDLE/state/join.env.XXXXXX")"
printf 'TOKEN=%s\nCA_HASH=%s\nCERTIFICATE_KEY=%s\nTOPOLOGY_HASH=%s\n' "$TOKEN" "$CA_HASH" "$CERTIFICATE_KEY" "$TOPOLOGY_HASH" > "$temporary"
chmod 0600 "$temporary"
mv "$temporary" "$BUNDLE/state/join.env"
printf 'Fresh join credentials written to state/join.env (valid for two hours). Transfer this file securely to joining hosts; do not publish it.\n'
