package topology

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"github.com/kubedraw/helmsman/backend/shared/api"
)

var reservedNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("224.0.0.0/3"),
}

func usableAddress(address netip.Addr) bool {
	if !address.Is4() || !address.IsGlobalUnicast() || address.IsLoopback() || address.IsLinkLocalUnicast() {
		return false
	}
	for _, network := range reservedNetworks {
		if network.Contains(address) {
			return false
		}
	}
	return true
}

func (a *analyzer) network(index int, key string) (netip.Prefix, bool) {
	text := setting(a.graph.Nodes[index], key)
	network, err := netip.ParsePrefix(text)
	if err != nil || !network.Addr().Is4() {
		return netip.Prefix{}, false // Catalog validation reports the format error.
	}
	field := nodeField(index, key)
	if network != network.Masked() {
		a.add(field, "CIDR must use the network address, without host bits.")
	}
	network = network.Masked()
	for _, reserved := range reservedNetworks {
		if network.Overlaps(reserved) {
			a.add(field, "Cluster CIDR overlaps a reserved IPv4 range.")
			break
		}
	}
	if key == "svcCidr" && network.Bits() > 28 {
		a.add(field, "Service CIDR must provide at least 16 addresses for the default Kubernetes and DNS services.")
	}
	if key == "podCidr" && network.Bits() > 24 {
		a.add(field, "Pod CIDR must accommodate the default /24 node subnets.")
	}
	return network, true
}

func (a *analyzer) checkNetworks() {
	cp := a.byKind["control-plane"]
	networks := []struct {
		index int
		key   string
		value netip.Prefix
	}{}
	var pod, service netip.Prefix
	havePod, haveService := false, false
	for _, index := range cp {
		for _, key := range []string{"podCidr", "svcCidr"} {
			network, ok := a.network(index, key)
			if !ok {
				continue
			}
			networks = append(networks, struct {
				index int
				key   string
				value netip.Prefix
			}{index, key, network})
			base, present := &pod, &havePod
			if key == "svcCidr" {
				base, present = &service, &haveService
			}
			if !*present {
				*base, *present = network, true
			} else if *base != network {
				a.add(nodeField(index, key), "Control planes must declare identical cluster CIDRs.")
			}
		}
	}
	for _, index := range a.byKind["cni"] {
		if network, ok := a.network(index, "podCidr"); ok {
			networks = append(networks, struct {
				index int
				key   string
				value netip.Prefix
			}{index, "podCidr", network})
			if havePod && network != pod {
				a.add(nodeField(index, "podCidr"), "CNI Pod CIDR must match the control-plane Pod CIDR.")
			}
		}
	}
	if havePod && haveService && pod.Overlaps(service) {
		for _, index := range cp {
			a.add(nodeField(index, "svcCidr"), "Pod and Service CIDRs must not overlap.")
		}
	}
	// The default controller-manager allocates one /24 Pod subnet per compute node.
	if havePod && pod.Bits() <= 24 && uint64(len(cp)+len(a.byKind["worker"])) > uint64(1)<<(24-pod.Bits()) {
		a.add("nodes", "Pod CIDR has insufficient /24 subnets for all control planes and workers.")
	}

	addresses := map[netip.Addr]int{}
	hostnames := map[string]int{}
	for index, node := range a.graph.Nodes {
		key, text, required := "", node.IP, false
		switch node.Type {
		case "control-plane", "worker", "etcd":
			key, required = "ip", true
		case "load-balancer":
			key, required = "vip", true
		}
		if key != "" {
			if configured, present := node.Properties[key]; present {
				text = configured
				if node.IP != "" && node.IP != configured {
					a.add(fmt.Sprintf("nodes[%d].ip", index), "Node IP conflicts with properties."+key+".")
				}
			}
		}
		field := fmt.Sprintf("nodes[%d].ip", index)
		if key != "" {
			field = nodeField(index, key)
		}
		if required && text == "" {
			a.add(field, "An explicit IPv4 address is required.")
		}
		// Check the root DTO independently: generators must not bypass settings using node.ip.
		if node.IP != "" {
			root, err := netip.ParseAddr(node.IP)
			if err != nil || !usableAddress(root) {
				a.add(fmt.Sprintf("nodes[%d].ip", index), "Node IP must be a usable unicast IPv4 address.")
			}
		}
		if text != "" {
			address, err := netip.ParseAddr(text)
			if err != nil || !usableAddress(address) {
				a.add(field, "Use a unicast IPv4 address outside reserved ranges.")
			} else {
				if first, exists := addresses[address]; exists {
					a.add(field, "IP address or VIP is already used by node "+a.graph.Nodes[first].ID+".")
				} else {
					addresses[address] = index
				}
				for _, network := range networks {
					if network.value.Contains(address) {
						a.add(field, "Host addresses and the API VIP must be outside every Pod and Service CIDR.")
						break
					}
				}
			}
		}
		if required {
			name := setting(node, "hostname")
			if explicit, present := node.Properties["hostname"]; present && !strings.EqualFold(explicit, node.Name) {
				a.add(fmt.Sprintf("nodes[%d].name", index), "Node name conflicts with properties.hostname.")
			}
			normalized := strings.ToLower(name)
			if first, exists := hostnames[normalized]; exists {
				a.add(nodeField(index, "hostname"), "Host name is already used by node "+a.graph.Nodes[first].ID+".")
			} else {
				hostnames[normalized] = index
			}
		}
	}
	if len(a.byKind["load-balancer"]) == 1 {
		a.result.ApiEndpoint = EndpointFor(a.graph.Nodes[a.byKind["load-balancer"][0]])
	} else if a.result.BootstrapNodeID != "" {
		a.result.ApiEndpoint = EndpointFor(a.graph.Nodes[a.byID[a.result.BootstrapNodeID]])
	}
}

func Address(node api.Node) string {
	if ip, present := node.Properties["ip"]; present {
		return ip
	}
	return node.IP
}

// EndpointFor normalizes numeric settings before rendering a TCP endpoint.
func EndpointFor(node api.Node) string {
	address, port := Address(node), 6443
	if node.Type == "load-balancer" {
		address = node.IP
		if vip, present := node.Properties["vip"]; present {
			address = vip
		}
		port = integer(node, "port")
	}
	if address == "" {
		return ""
	}
	return address + ":" + strconv.Itoa(port)
}
