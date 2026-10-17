package generator

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"strings"
	"testing"
)

func TestRuntimePKIRestrictsLeafKeysToTheirHosts(t *testing.T) {
	p := RuntimePlan{TopologyHash: strings.Repeat("a", 64), BootstrapIP: "10.0.0.10", RegistryHost: "registry.test", RegistryIP: "10.0.0.20", Monitoring: true, Hosts: []RuntimeHost{{Kind: "control-plane", Key: "cp", IP: "10.0.0.10"}, {Kind: "worker", Key: "worker", IP: "10.0.0.20"}, {Kind: "etcd", Key: "etcd-1", Name: "etcd-1", IP: "10.0.0.30"}}}
	files, known, e := RuntimeSecrets(p)
	if e != nil {
		t.Fatal(e)
	}
	if len(known) != 2 || len(known[0]) != 48 || known[0] == known[1] {
		t.Fatal("password generation failed")
	}
	all := map[string]map[string][]byte{}
	for ip, list := range files {
		all[ip] = map[string][]byte{}
		for _, f := range list {
			all[ip][f.Path] = f.Content
			if strings.Contains(f.Path, "authority") || strings.HasSuffix(f.Path, "ca.key") {
				t.Fatal("CA key escaped memory")
			}
			if strings.HasSuffix(f.Path, ".key") || strings.HasSuffix(f.Path, "admin-password") {
				if f.Mode != 0600 {
					t.Fatal("private permissions")
				}
			}
			if ip == "10.0.0.20" && strings.HasSuffix(f.Path, ".key") {
				t.Fatal("worker received leaf private key")
			}
			if strings.Contains(f.Path, "members/") && ip != "10.0.0.30" {
				t.Fatal("etcd member private files delivered to another host")
			}
		}
	}
	verify := func(ip, prefix, caPath, dns string, usage x509.ExtKeyUsage) {
		t.Helper()
		m := all[ip]
		pair, e := tls.X509KeyPair(m[prefix+".crt"], m[prefix+".key"])
		if e != nil {
			t.Fatal(e)
		}
		cert, e := x509.ParseCertificate(pair.Certificate[0])
		if e != nil {
			t.Fatal(e)
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(m[caPath]) {
			t.Fatal("CA missing")
		}
		if _, e = cert.Verify(x509.VerifyOptions{Roots: roots, DNSName: dns, KeyUsages: []x509.ExtKeyUsage{usage}}); e != nil {
			t.Fatal(e)
		}
	}
	base := "secrets/etcd/members/etcd-1/"
	verify("10.0.0.30", base+"server", base+"ca.crt", "10.0.0.30", x509.ExtKeyUsageServerAuth)
	verify("10.0.0.30", base+"peer", base+"ca.crt", "etcd-1", x509.ExtKeyUsageServerAuth)
	verify("10.0.0.30", base+"peer", base+"ca.crt", "", x509.ExtKeyUsageClientAuth)
	verify("10.0.0.10", "secrets/etcd/client/client", "secrets/etcd/client/ca.crt", "", x509.ExtKeyUsageClientAuth)
	verify("10.0.0.10", "secrets/registry/tls", "secrets/registry/ca.crt", "registry.test", x509.ExtKeyUsageServerAuth)
	block, _ := pem.Decode(all["10.0.0.30"][base+"server.crt"])
	cert, _ := x509.ParseCertificate(block.Bytes)
	if !cert.IPAddresses[0].Equal(net.ParseIP("10.0.0.30")) {
		t.Fatal("etcd IP SAN missing")
	}
}
