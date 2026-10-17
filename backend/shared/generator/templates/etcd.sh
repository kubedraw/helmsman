#!/usr/bin/env bash
set -euo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
BUNDLE="$(cd -- "$SCRIPT_DIR/../.." && pwd)"
source "$BUNDLE/lib/common.sh"
require_prepared
check_host {{q .Host.IP}}
source_directory="$BUNDLE/secrets/etcd/members/{{.Host.Key}}"
[[ -f "$source_directory/ca.crt" && -f "$source_directory/server.crt" && -f "$source_directory/peer.crt" ]] ||
  fail "Generate and copy this etcd member's certificates first."
[[ ! -f /etc/kubernetes/manifests/etcd.yaml ]] || fail "An etcd manifest already exists. This script installs new members only."
install -d -m 0700 /etc/kubernetes/pki/etcd
for name in server peer healthcheck-client; do
  openssl verify -CAfile "$source_directory/ca.crt" "$source_directory/$name.crt" >/dev/null
  install -m 0644 "$source_directory/$name.crt" "/etc/kubernetes/pki/etcd/$name.crt"
  install -m 0600 "$source_directory/$name.key" "/etc/kubernetes/pki/etcd/$name.key"
done
install -m 0644 "$source_directory/ca.crt" /etc/kubernetes/pki/etcd/ca.crt
require_empty_directory {{q .Host.Node.Properties.dataDir}}
install -d -m 0700 {{q .Host.Node.Properties.dataDir}}
kubeadm config validate --config "$SCRIPT_DIR/kubeadm-etcd.yaml"
kubeadm init phase etcd local --config "$SCRIPT_DIR/kubeadm-etcd.yaml"
install -d -m 0755 /var/lib/kubelet
install -m 0644 "$SCRIPT_DIR/kubelet-etcd.yaml" /var/lib/kubelet/helmsman-etcd.yaml
install -d -m 0755 /etc/systemd/system/kubelet.service.d
cat > /etc/systemd/system/kubelet.service.d/20-helmsman-etcd.conf <<'SERVICE'
[Service]
ExecStart=
ExecStart=/usr/bin/kubelet --config=/var/lib/kubelet/helmsman-etcd.yaml
SERVICE
systemctl daemon-reload
systemctl enable --now kubelet
systemctl restart kubelet
printf 'External etcd static pod configured: %s. Start every declared member before bootstrapping the API.\n' {{q .Host.Name}}
