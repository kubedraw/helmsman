package generator

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"math/big"
	"net"
	"strings"
	"time"
)

type RuntimeHost struct {
	NodeID        string       `json:"node_id"`
	Kind          api.NodeType `json:"kind"`
	Key           string       `json:"key"`
	Name          string       `json:"name"`
	IP            string       `json:"ip"`
	FailureDomain string       `json:"failure_domain"`
}
type RuntimePlan struct {
	TopologyHash    string        `json:"topology_hash"`
	BootstrapIP     string        `json:"bootstrap_ip"`
	Hosts           []RuntimeHost `json:"hosts"`
	RegistryHost    string        `json:"registry_host,omitempty"`
	RegistryIP      string        `json:"registry_ip,omitempty"`
	Monitoring      bool          `json:"monitoring"`
	ManualTLSDomain string        `json:"manual_tls_domain,omitempty"`
}
type PrivateFile struct {
	Path    string
	Content []byte
	Mode    int64
}

func (b *bundle) addRuntimePlan() {
	plan := RuntimePlan{TopologyHash: b.response.TopologyHash, BootstrapIP: b.bootstrap.IP, RegistryHost: b.registryHost, RegistryIP: b.registryIP, Monitoring: b.find("monitoring") != nil, Hosts: []RuntimeHost{}}
	for _, h := range b.hosts {
		domain := property(h.Node, "failureDomain")
		if h.Node.Type == "load-balancer" {
			domains := strings.Split(property(h.Node, "failureDomains"), ",")
			if h.Member < len(domains) {
				domain = strings.TrimSpace(domains[h.Member])
			}
		}
		plan.Hosts = append(plan.Hosts, RuntimeHost{NodeID: h.Node.ID, Kind: h.Node.Type, Key: h.Key, Name: h.Name, IP: h.IP, FailureDomain: domain})
	}
	if n := b.find("ingress"); n != nil && property(*n, "tls") == "manual" {
		plan.ManualTLSDomain = property(*n, "tlsDomain")
	}
	raw, _ := json.MarshalIndent(plan, "", "  ")
	b.add("runtime/plan.json", "config", "", "0644", string(raw)+"\n")
}
func Runtime(bundle api.GenerateResponse) (RuntimePlan, error) {
	for _, a := range bundle.Artifacts {
		if a.Path == "runtime/plan.json" {
			var p RuntimePlan
			e := json.Unmarshal([]byte(a.Content), &p)
			if e != nil || p.TopologyHash != bundle.TopologyHash || len(p.Hosts) == 0 {
				return p, errors.New("invalid runtime plan")
			}
			return p, nil
		}
	}
	return RuntimePlan{}, errors.New("runtime plan missing")
}

type authority struct {
	certificate *x509.Certificate
	key         *rsa.PrivateKey
	pem         []byte
}

func serial() (*big.Int, error) { return rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128)) }
func ca(name string) (authority, error) {
	key, e := rsa.GenerateKey(rand.Reader, 3072)
	if e != nil {
		return authority{}, e
	}
	s, e := serial()
	if e != nil {
		return authority{}, e
	}
	template := &x509.Certificate{SerialNumber: s, Subject: pkix.Name{CommonName: name}, NotBefore: time.Now().Add(-5 * time.Minute), NotAfter: time.Now().AddDate(10, 0, 0), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
	der, e := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if e != nil {
		return authority{}, e
	}
	certificate, e := x509.ParseCertificate(der)
	return authority{certificate, key, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})}, e
}
func leaf(a authority, name string, dns []string, ips []net.IP, usage []x509.ExtKeyUsage) ([]byte, []byte, error) {
	key, e := rsa.GenerateKey(rand.Reader, 3072)
	if e != nil {
		return nil, nil, e
	}
	s, e := serial()
	if e != nil {
		return nil, nil, e
	}
	template := &x509.Certificate{SerialNumber: s, Subject: pkix.Name{CommonName: name}, NotBefore: time.Now().Add(-5 * time.Minute), NotAfter: time.Now().AddDate(1, 0, 0), BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment, ExtKeyUsage: usage, DNSNames: dns, IPAddresses: ips}
	der, e := x509.CreateCertificate(rand.Reader, template, a.certificate, &key.PublicKey, a.key)
	if e != nil {
		return nil, nil, e
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}), nil
}

// RuntimeSecrets creates ephemeral leaf keys. CA private keys never leave this function.
func RuntimeSecrets(p RuntimePlan) (map[string][]PrivateFile, []string, error) {
	files := map[string][]PrivateFile{}
	secrets := []string{}
	add := func(ip, name string, content []byte, mode int64) {
		files[ip] = append(files[ip], PrivateFile{name, content, mode})
	}
	pair := func(a authority, ip, prefix, name string, dns []string, ips []net.IP, usage []x509.ExtKeyUsage) error {
		crt, key, e := leaf(a, name, dns, ips, usage)
		if e != nil {
			return e
		}
		add(ip, prefix+".crt", crt, 0644)
		add(ip, prefix+".key", key, 0600)
		return nil
	}
	hasEtcd := false
	for _, h := range p.Hosts {
		hasEtcd = hasEtcd || h.Kind == "etcd"
	}
	if hasEtcd {
		a, e := ca("Helmsman etcd CA")
		if e != nil {
			return nil, nil, e
		}
		crt, key, e := leaf(a, "kube-apiserver-etcd-client", nil, nil, []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth})
		if e != nil {
			return nil, nil, e
		}
		for _, h := range p.Hosts {
			if h.Kind == "control-plane" {
				add(h.IP, "secrets/etcd/client/ca.crt", a.pem, 0644)
				add(h.IP, "secrets/etcd/client/client.crt", crt, 0644)
				add(h.IP, "secrets/etcd/client/client.key", key, 0600)
			}
			if h.Kind != "etcd" {
				continue
			}
			prefix := "secrets/etcd/members/" + h.Key
			add(h.IP, prefix+"/ca.crt", a.pem, 0644)
			for _, role := range []string{"server", "peer", "healthcheck-client"} {
				dns := []string{h.Name, "localhost"}
				ips := []net.IP{net.ParseIP(h.IP), net.ParseIP("127.0.0.1")}
				usage := []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
				name := h.Name
				if role == "peer" {
					usage = append(usage, x509.ExtKeyUsageClientAuth)
				}
				if role == "healthcheck-client" {
					dns = nil
					ips = nil
					usage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
					name = "kube-etcd-healthcheck-client"
				}
				if e := pair(a, h.IP, prefix+"/"+role, name, dns, ips, usage); e != nil {
					return nil, nil, e
				}
			}
		}
	}
	password := func(directory string) error {
		raw := make([]byte, 24)
		if _, e := rand.Read(raw); e != nil {
			return e
		}
		value := hex.EncodeToString(raw)
		add(p.BootstrapIP, "secrets/"+directory+"/admin-password", []byte(value), 0600)
		secrets = append(secrets, value)
		return nil
	}
	if p.RegistryHost != "" {
		a, e := ca("Helmsman registry CA")
		if e != nil {
			return nil, nil, e
		}
		if e = pair(a, p.BootstrapIP, "secrets/registry/tls", p.RegistryHost, []string{p.RegistryHost}, []net.IP{net.ParseIP(p.RegistryIP)}, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}); e != nil {
			return nil, nil, e
		}
		for _, h := range p.Hosts {
			add(h.IP, "secrets/registry/ca.crt", a.pem, 0644)
		}
		if e = password("registry"); e != nil {
			return nil, nil, e
		}
	}
	if p.Monitoring {
		if e := password("monitoring"); e != nil {
			return nil, nil, e
		}
	}
	return files, secrets, nil
}
