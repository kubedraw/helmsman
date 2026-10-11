package topology

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
)

var networkInterface = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,14}$")

func (a *analyzer) checkLoadBalancers() {
	used := map[netip.Addr]bool{}
	for _, node := range a.graph.Nodes {
		text := Address(node)
		if node.Type == "load-balancer" {
			text = setting(node, "vip")
		}
		if ip, err := netip.ParseAddr(text); err == nil {
			used[ip] = true
		}
	}
	for _, index := range a.byKind["load-balancer"] {
		node := a.graph.Nodes[index]
		members := strings.Split(setting(node, "memberIps"), ",")
		if len(members) != integer(node, "replicas") {
			a.add(nodeField(index, "memberIps"), "Declare one physical member IP per load-balancer replica.")
		}
		vip, _ := netip.ParseAddr(setting(node, "vip"))
		prefix := netip.PrefixFrom(vip, integer(node, "vipPrefix")).Masked()
		if !subnetHost(vip, prefix) {
			a.add(nodeField(index, "vip"), "VIP must not be the network or broadcast address of its subnet.")
		}
		if name := setting(node, "networkInterface"); name != "" && !networkInterface.MatchString(name) {
			a.add(nodeField(index, "networkInterface"), "Use a Linux interface name with letters, digits, dots, underscores or hyphens.")
		}
		for _, text := range members {
			ip, err := netip.ParseAddr(strings.TrimSpace(text))
			if err != nil || !usableAddress(ip) {
				a.add(nodeField(index, "memberIps"), "Load-balancer members need usable unicast IPv4 addresses.")
				continue
			}
			if used[ip] {
				a.add(nodeField(index, "memberIps"), "Load-balancer member IP conflicts with another host, member or VIP.")
			}
			used[ip] = true
			if !subnetHost(ip, prefix) {
				a.add(nodeField(index, "memberIps"), "Member IP must not be the network or broadcast address of its subnet.")
			}
			if !prefix.Contains(ip) && prefix.Bits() < 32 {
				a.add(nodeField(index, "memberIps"), "Load-balancer members and VIP must share the declared VIP subnet.")
			}
			for _, cp := range a.byKind["control-plane"] {
				for _, key := range []string{"podCidr", "svcCidr"} {
					if network, err := netip.ParsePrefix(setting(a.graph.Nodes[cp], key)); err == nil && network.Contains(ip) {
						a.add(nodeField(index, "memberIps"), fmt.Sprintf("Load-balancer member IP overlaps %s.", key))
					}
				}
			}
		}
	}
}

func subnetHost(ip netip.Addr, prefix netip.Prefix) bool {
	if !prefix.IsValid() || !ip.Is4() || prefix.Bits() > 30 {
		return true
	}
	bytes := ip.As4()
	mask := (uint32(1) << (32 - prefix.Bits())) - 1
	host := binary.BigEndian.Uint32(bytes[:]) & mask
	return host != 0 && host != mask
}
