#!/usr/bin/env bash
set -euo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
BUNDLE="$(cd -- "$SCRIPT_DIR/../.." && pwd)"
source "$BUNDLE/lib/common.sh"
require_prepared
check_host {{q .Host.IP}}
[[ ! -f /etc/kubernetes/admin.conf ]] || fail "This control-plane is already initialized. Use its refresh-join action to renew credentials."
{{if .ExternalEtcd}}install_external_etcd_client
{{end}}
kubeadm config validate --config "$SCRIPT_DIR/kubeadm-init.yaml"
kubeadm config images pull --config "$SCRIPT_DIR/kubeadm-init.yaml"
kubeadm init --config "$SCRIPT_DIR/kubeadm-init.yaml" --skip-token-print
bash "$SCRIPT_DIR/refresh-join.sh"
printf 'Bootstrap initialized. Install CNI and follow the bundle execution plan.\n'
