#!/usr/bin/env bash
set -euo pipefail
BUNDLE="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
host="${1:-}"
action="${2:-}"
if [[ $# -ge 2 ]]; then shift 2; fi
case "$host:$action" in
{{range .Hosts}}
  {{q (printf "%s:prepare" .Name)}}) exec bash "$BUNDLE/hosts/{{.Key}}/prepare.sh" "$@" ;;
{{if eq .Node.Type "load-balancer"}}
  {{q (printf "%s:lb" .Name)}}) exec bash "$BUNDLE/hosts/{{.Key}}/lb.sh" "$@" ;;
{{else if eq .Node.Type "etcd"}}
  {{q (printf "%s:etcd" .Name)}}) exec bash "$BUNDLE/hosts/{{.Key}}/etcd.sh" "$@" ;;
{{else if eq .Key $.Bootstrap.Key}}
  {{q (printf "%s:init" .Name)}}) exec bash "$BUNDLE/hosts/{{.Key}}/init.sh" "$@" ;;
  {{q (printf "%s:refresh-join" .Name)}}) exec bash "$BUNDLE/hosts/{{.Key}}/refresh-join.sh" "$@" ;;
{{else}}
  {{q (printf "%s:join" .Name)}}) exec bash "$BUNDLE/hosts/{{.Key}}/join.sh" "$@" ;;
{{end}}{{end}}
{{range .Nodes}}{{if or (eq .Type "cni") (eq .Type "ingress") (eq .Type "storage") (eq .Type "registry") (eq .Type "dns") (eq .Type "monitoring")}}
  {{q (printf "cluster:%s" .Type)}}) exec bash "$BUNDLE/cluster/{{.Type}}/install.sh" "$@" ;;
{{end}}{{end}}
  'cluster:finalize') exec bash "$BUNDLE/cluster/finalize.sh" "$@" ;;
  'operator:pki') exec bash "$BUNDLE/operator/generate-pki.sh" "$@" ;;
  *) printf 'Usage: bash run.sh HOSTNAME ACTION [JOIN_CREDENTIALS]\n       bash run.sh operator pki\n       bash run.sh cluster COMPONENT\nSee README.md and manifest.json for this bundle execution plan.\n' >&2; exit 2 ;;
esac
