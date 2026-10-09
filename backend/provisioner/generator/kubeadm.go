package generator

import (
	"bytes"
	"fmt"
	"strings"
	"text/template"

	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/catalog"
	analysis "github.com/kubedraw/helmsman/backend/shared/topology"
	"github.com/kubedraw/helmsman/backend/topology/model"
)

const kubeadmTemplate = `apiVersion: kubeadm.k8s.io/v1beta4
kind: InitConfiguration
localAPIEndpoint:
  advertiseAddress: {{.ControlPlaneIP}}
  bindPort: 6443
nodeRegistration:
  criSocket: "unix:///run/{{.CRI}}/{{.CRI}}.sock"
---
apiVersion: kubeadm.k8s.io/v1beta4
kind: ClusterConfiguration
kubernetesVersion: {{.KubernetesVersion}}
controlPlaneEndpoint: "{{.ControlPlaneEndpoint}}"
networking:
  serviceSubnet: "{{.ServiceSubnet}}"
  podSubnet: "{{.PodSubnet}}"
  dnsDomain: "{{.DNSDomain}}"
{{if .ExternalEtcdEndpoints}}etcd:
  external:
    endpoints:
{{range .ExternalEtcdEndpoints}}      - "{{.}}"
{{end}}    caFile: "/etc/kubernetes/pki/etcd/ca.crt"
    certFile: "/etc/kubernetes/pki/apiserver-etcd-client.crt"
    keyFile: "/etc/kubernetes/pki/apiserver-etcd-client.key"
{{end}}`

type KubeadmConfig struct {
	ControlPlaneIP        string
	ControlPlaneEndpoint  string
	KubernetesVersion     string
	PodSubnet             string
	ServiceSubnet         string
	CRI                   string
	DNSDomain             string
	ExternalEtcdEndpoints []string
}

func GenerateKubeadmConfig(topology *model.Topology, version string) (string, error) {
	cp := topology.FindFirst("control-plane")
	if cp == nil {
		return "", fmt.Errorf("no control-plane node found")
	}

	cpIP := cp.IP
	if cpIP == "" {
		cpIP = cp.Prop("ip", "")
	}
	if cpIP == "" {
		return "", fmt.Errorf("control-plane node has no IP")
	}

	podSubnet := "10.244.0.0/16"
	svcSubnet := cp.Prop("svcCidr", "10.96.0.0/12")
	cri := cp.Prop("cri", "containerd")

	if cni := topology.FindFirst("cni"); cni != nil {
		podSubnet = cni.Prop("podCidr", podSubnet)
	} else if v := cp.Prop("podCidr", ""); v != "" {
		podSubnet = v
	}

	endpoint := analysis.EndpointFor(*cp)
	if lb := topology.FindFirst("load-balancer"); lb != nil {
		if lbEndpoint := analysis.EndpointFor(*lb); lbEndpoint != "" {
			endpoint = lbEndpoint
		}
	}

	k8sVersion := version
	if k8sVersion == "" {
		k8sVersion = cp.Prop("k8sVersion", catalog.DefaultProperty(api.NodeTypeControlPlane, "k8sVersion"))
	}
	if !strings.HasPrefix(k8sVersion, "v") {
		k8sVersion = "v" + k8sVersion
	}

	dnsDomain := "cluster.local"
	if dns := topology.FindFirst("dns"); dns != nil {
		dnsDomain = dns.Prop("domain", dnsDomain)
	}
	etcdEndpoints := []string{}
	for _, node := range topology.Nodes {
		if node.Type == api.NodeTypeEtcd {
			address := node.IP
			if address == "" {
				address = node.Prop("ip", "")
			}
			etcdEndpoints = append(etcdEndpoints, "https://"+address+":2379")
		}
	}

	data := KubeadmConfig{
		ControlPlaneIP:        cpIP,
		ControlPlaneEndpoint:  endpoint,
		KubernetesVersion:     k8sVersion,
		PodSubnet:             podSubnet,
		ServiceSubnet:         svcSubnet,
		CRI:                   cri,
		DNSDomain:             dnsDomain,
		ExternalEtcdEndpoints: etcdEndpoints,
	}

	tmpl, err := template.New("kubeadm").Parse(kubeadmTemplate)
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", err
	}

	return buf.String(), nil
}
