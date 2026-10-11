#!/usr/bin/env bash
set -euo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
BUNDLE="$(cd -- "$SCRIPT_DIR/.." && pwd)"
source "$BUNDLE/lib/common.sh"
require_prepared
check_host {{q .Bootstrap.IP}}
export KUBECONFIG=/etc/kubernetes/admin.conf
{{range .Hosts}}{{if or (eq .Node.Type "control-plane") (eq .Node.Type "worker")}}
kubectl wait --for=condition=Ready node/{{.Name}} --timeout=10m
{{end}}{{end}}
{{if and .HA (eq .CNI.Properties.provider "cilium")}}
kubectl -n kube-system scale deployment/cilium-operator --replicas=2
kubectl -n kube-system rollout status deployment/cilium-operator --timeout=10m
{{end}}
kubectl -n kube-system rollout status deployment/coredns --timeout=10m
kubectl get nodes -o wide
printf 'Declared nodes passed readiness checks. Review workloads, storage and network health before use.\n'
