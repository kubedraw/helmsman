#!/usr/bin/env bash
set -euo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
BUNDLE="$(cd -- "$SCRIPT_DIR/../.." && pwd)"
source "$BUNDLE/lib/common.sh"
require_prepared
check_host {{q .Host.IP}}
[[ ! -f /etc/kubernetes/kubelet.conf ]] || fail "This host already joined a cluster."
credentials="${1:-$BUNDLE/state/join.env}"
read_join_credentials "$credentials" {{if eq .Host.Node.Type "control-plane"}}1{{else}}0{{end}}
{{if and .ExternalEtcd (eq .Host.Node.Type "control-plane")}}install_external_etcd_client
{{end}}
install -d -m 0700 /var/lib/helmsman
config="$(mktemp /var/lib/helmsman/join.XXXXXX.yaml)"
trap 'rm -f -- "$config"' EXIT
sed -e "s/__BOOTSTRAP_TOKEN__/$TOKEN/g" -e "s/__CA_HASH__/$CA_HASH/g" -e "s/__CERTIFICATE_KEY__/$CERTIFICATE_KEY/g" "$SCRIPT_DIR/kubeadm-join.yaml.in" > "$config"
kubeadm config validate --config "$config"
kubeadm join --config "$config"
printf 'Host joined: %s\n' {{q .Host.Name}}
