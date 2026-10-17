package generator

func (b *bundle) context() map[string]any {
	etcd := []host{}
	for _, h := range b.hosts {
		if h.Node.Type == "etcd" {
			etcd = append(etcd, h)
		}
	}
	return map[string]any{
		"Bootstrap": b.bootstrap, "Hosts": b.hosts, "Nodes": b.graph.Nodes, "EtcdHosts": etcd,
		"Hash": b.response.TopologyHash, "HA": b.result.Ha.Enabled, "Steps": b.response.Steps,
		"RegistryHost": b.registryHost, "RegistryIP": b.registryIP, "Registry": b.find("registry"),
		"CNI": b.find("cni"), "DNS": b.find("dns"), "Version": b.version, "Monitoring": b.find("monitoring"),
	}
}
func (b *bundle) addPKIConfigs() {
	for _, h := range b.hosts {
		if h.Node.Type != "etcd" {
			continue
		}
		for _, role := range []string{"server", "peer"} {
			config := "basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth"
			if role == "peer" {
				config += ",clientAuth"
			}
			config += "\nsubjectAltName=DNS:" + h.Name + ",DNS:localhost,IP:" + h.IP + ",IP:127.0.0.1\n"
			b.add("pki/etcd/"+h.Key+"-"+role+".ext", "config", h.Node.ID, "0644", config)
		}
	}
	if len(b.members("etcd")) > 0 {
		b.add("pki/etcd/client.ext", "config", "", "0644", "basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature,keyEncipherment\nextendedKeyUsage=clientAuth\n")
	}
	if n := b.find("registry"); n != nil {
		b.add("pki/registry.ext", "config", n.ID, "0644", "basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth\nsubjectAltName=DNS:"+b.registryHost+",IP:"+b.registryIP+"\n")
	}
}
