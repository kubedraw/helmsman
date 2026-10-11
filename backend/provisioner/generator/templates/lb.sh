#!/usr/bin/env bash
set -euo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
BUNDLE="$(cd -- "$SCRIPT_DIR/../.." && pwd)"
source "$BUNDLE/lib/common.sh"
need_root
check_marker
[[ -f /var/lib/helmsman/topology.sha256 ]] || fail "Run this LB host's prepare action first."
check_host {{q .Host.IP}}
interface={{q .Host.Node.Properties.networkInterface}}
if [[ -z "$interface" ]]; then
  interface="$(ip -4 route get {{q .Host.Node.Properties.vip}} | awk '{for(i=1;i<=NF;i++)if($i=="dev"){print $(i+1);exit}}')"
fi
[[ "$interface" =~ ^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,14}$ ]] || fail "Unable to select a valid VIP network interface."
ip link show dev "$interface" >/dev/null
export DEBIAN_FRONTEND=noninteractive
{{if eq .Host.Node.Properties.engine "nginx"}}
apt-get install -y nginx libnginx-mod-stream keepalived
if [[ -f /etc/nginx/nginx.conf && ! -f /etc/nginx/nginx.conf.pre-helmsman ]]; then cp /etc/nginx/nginx.conf /etc/nginx/nginx.conf.pre-helmsman; fi
install -m 0644 "$SCRIPT_DIR/nginx.conf" /etc/nginx/nginx.conf
nginx -t
systemctl enable --now nginx
systemctl restart nginx
{{else}}
# Keepalived coordinates VIP failover; HAProxy provides the TCP proxy.
apt-get install -y haproxy keepalived
if [[ -f /etc/haproxy/haproxy.cfg && ! -f /etc/haproxy/haproxy.cfg.pre-helmsman ]]; then cp /etc/haproxy/haproxy.cfg /etc/haproxy/haproxy.cfg.pre-helmsman; fi
install -m 0644 "$SCRIPT_DIR/haproxy.cfg" /etc/haproxy/haproxy.cfg
haproxy -c -f /etc/haproxy/haproxy.cfg
systemctl enable --now haproxy
systemctl restart haproxy
{{end}}
install -m 0700 "$SCRIPT_DIR/check-proxy.sh" /usr/local/sbin/helmsman-lb-check
sed "s/__NETWORK_INTERFACE__/$interface/g" "$SCRIPT_DIR/keepalived.conf.in" > /etc/keepalived/keepalived.conf
keepalived --config-test --use-file /etc/keepalived/keepalived.conf
systemctl enable --now keepalived
systemctl restart keepalived
printf 'TCP proxy and VIP configured on %s. Permit VRRP between the declared members.\n' {{q .Host.Name}}
