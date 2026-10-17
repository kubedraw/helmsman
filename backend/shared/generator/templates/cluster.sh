#!/usr/bin/env bash
set -euo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
BUNDLE="$(cd -- "$SCRIPT_DIR/../.." && pwd)"
source "$BUNDLE/lib/common.sh"
require_prepared
check_host {{q .Bootstrap.IP}}
need_commands kubectl helm
export KUBECONFIG=/etc/kubernetes/admin.conf
kubectl get --raw='/readyz' >/dev/null
{{if .WaitWorkers}}{{range .WorkerNodes}}
kubectl wait --for=condition=Ready node/{{.Properties.hostname}} --timeout=10m
{{end}}{{end}}
{{range .Commands}}{{.}}
{{end}}
