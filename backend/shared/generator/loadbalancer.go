package generator

import (
	"fmt"
	"strconv"
	"strings"

	analysis "github.com/kubedraw/helmsman/backend/shared/topology"
)

func (b *bundle) addLoadBalancer(h host) error {
	prefix := "hosts/" + h.Key + "/"
	port := number(h.Node, "port")
	backendLines := ""
	nginxLines := ""
	for _, n := range b.members("control-plane") {
		backendLines += fmt.Sprintf("    server %s %s:6443 check check-ssl verify none inter 3s fall 3 rise 2\n", property(n, "hostname"), analysis.Address(n))
		nginxLines += fmt.Sprintf("        server %s:6443 max_fails=3 fail_timeout=10s;\n", analysis.Address(n))
	}
	config := "global\n    log /dev/log local0\n    user haproxy\n    group haproxy\n    daemon\ndefaults\n    mode tcp\n    timeout connect 5s\n    timeout client 10m\n    timeout server 10m\n"
	config += fmt.Sprintf("frontend kubernetes\n    bind *:%d\n    default_backend control_planes\nbackend control_planes\n    balance roundrobin\n", port) + backendLines
	b.add(prefix+"haproxy.cfg", "config", h.Node.ID, "0644", config)
	nginx := "include /etc/nginx/modules-enabled/*.conf;\nworker_processes auto;\nevents { worker_connections 1024; }\nstream {\n    upstream control_planes {\n" + nginxLines + "    }\n"
	nginx += fmt.Sprintf("    server {\n        listen %d;\n        proxy_pass control_planes;\n        proxy_connect_timeout 5s;\n        proxy_timeout 10m;\n    }\n}\n", port)
	b.add(prefix+"nginx.conf", "config", h.Node.ID, "0644", nginx)
	peers := []string{}
	for _, ip := range strings.Split(property(h.Node, "memberIps"), ",") {
		ip = strings.TrimSpace(ip)
		if ip != h.IP {
			peers = append(peers, "        "+ip)
		}
	}
	keepalived := "global_defs {\n    enable_script_security\n    script_user root\n}\nvrrp_script check_proxy {\n    script \"/usr/local/sbin/helmsman-lb-check\"\n    interval 2\n    fall 2\n    rise 2\n    weight -50\n}\nvrrp_instance KUBERNETES_API {\n    state BACKUP\n    interface __NETWORK_INTERFACE__\n"
	// A deterministic cluster-local VRRP ID; it is not an authentication secret.
	vrid, _ := strconv.ParseUint(b.response.TopologyHash[:8], 16, 32)
	keepalived += fmt.Sprintf("    virtual_router_id %d\n    priority %d\n    advert_int 1\n", vrid%255+1, 200-h.Member*5)
	if len(peers) > 0 {
		keepalived += "    unicast_src_ip " + h.IP + "\n    unicast_peer {\n" + strings.Join(peers, "\n") + "\n    }\n"
	}
	keepalived += fmt.Sprintf("    virtual_ipaddress {\n        %s/%d dev __NETWORK_INTERFACE__\n    }\n    track_script { check_proxy }\n}\n", property(h.Node, "vip"), number(h.Node, "vipPrefix"))
	b.add(prefix+"keepalived.conf.in", "config", h.Node.ID, "0644", keepalived)
	proxy := "haproxy"
	if property(h.Node, "engine") == "nginx" {
		proxy = "nginx"
	}
	check := "#!/usr/bin/env bash\nset -euo pipefail\npidof " + proxy + " >/dev/null\n"
	b.add(prefix+"check-proxy.sh", "script", h.Node.ID, "0700", check)
	return nil
}
