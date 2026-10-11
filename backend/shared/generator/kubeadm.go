package generator

import (
	"fmt"
	"slices"
	"strings"

	"github.com/kubedraw/helmsman/backend/shared/api"
	analysis "github.com/kubedraw/helmsman/backend/shared/topology"
)

func (b *bundle) registration(h host) map[string]any {
	args := []map[string]string{{"name": "node-ip", "value": h.IP}}
	labels := sortedLabels(nodeLabels(h.Node, b.find("storage") != nil))
	if len(labels) > 0 {
		args = append(args, map[string]string{"name": "node-labels", "value": strings.Join(labels, ",")})
	}
	registration := map[string]any{"name": h.Name, "criSocket": socket(h.Runtime), "kubeletExtraArgs": args}
	if h.Node.Type == "worker" {
		registration["taints"] = []any{}
	}
	return registration
}
func (b *bundle) clusterConfig() map[string]any {
	cp := b.bootstrap.Node
	domain := "cluster.local"
	if dns := b.find("dns"); dns != nil {
		domain = property(*dns, "domain")
	}
	config := map[string]any{
		"apiVersion": "kubeadm.k8s.io/v1beta4", "kind": "ClusterConfiguration",
		"kubernetesVersion": "v" + b.version, "controlPlaneEndpoint": b.result.ApiEndpoint,
		"networking": map[string]any{"podSubnet": property(cp, "podCidr"), "serviceSubnet": property(cp, "svcCidr"), "dnsDomain": domain},
		"apiServer":  map[string]any{"certSANs": []string{strings.Split(b.result.ApiEndpoint, ":")[0]}},
	}
	if etcd := b.members("etcd"); len(etcd) > 0 {
		endpoints := []string{}
		for _, n := range etcd {
			endpoints = append(endpoints, "https://"+analysis.Address(n)+":2379")
		}
		config["etcd"] = map[string]any{"external": map[string]any{
			"endpoints": endpoints, "caFile": "/etc/kubernetes/pki/etcd/ca.crt",
			"certFile": "/etc/kubernetes/pki/apiserver-etcd-client.crt", "keyFile": "/etc/kubernetes/pki/apiserver-etcd-client.key",
		}}
	}
	return config
}
func (b *bundle) kubeadmInit(h host) string {
	init := map[string]any{
		"apiVersion": "kubeadm.k8s.io/v1beta4", "kind": "InitConfiguration",
		"bootstrapTokens":  []map[string]string{{"ttl": "2h"}},
		"localAPIEndpoint": map[string]any{"advertiseAddress": h.IP, "bindPort": 6443}, "nodeRegistration": b.registration(h),
	}
	kubelet := map[string]any{"apiVersion": "kubelet.config.k8s.io/v1beta1", "kind": "KubeletConfiguration", "cgroupDriver": "systemd", "failSwapOn": true}
	return yamlText(init) + "---\n" + yamlText(b.clusterConfig()) + "---\n" + yamlText(kubelet)
}
func (b *bundle) kubeadmJoin(h host) string {
	config := map[string]any{
		"apiVersion": "kubeadm.k8s.io/v1beta4", "kind": "JoinConfiguration", "nodeRegistration": b.registration(h),
		"discovery": map[string]any{"bootstrapToken": map[string]any{
			"apiServerEndpoint": b.result.ApiEndpoint, "token": "__BOOTSTRAP_TOKEN__", "caCertHashes": []string{"__CA_HASH__"},
		}},
	}
	if h.Node.Type == "control-plane" {
		config["controlPlane"] = map[string]any{
			"certificateKey": "__CERTIFICATE_KEY__", "localAPIEndpoint": map[string]any{"advertiseAddress": h.IP, "bindPort": 6443},
		}
	}
	return yamlText(config)
}
func (b *bundle) etcdConfig(h host) string {
	peers := []string{}
	for _, n := range b.members("etcd") {
		peers = append(peers, property(n, "hostname")+"=https://"+analysis.Address(n)+":2380")
	}
	args := []map[string]string{
		{"name": "name", "value": h.Name}, {"name": "initial-cluster", "value": strings.Join(peers, ",")},
		{"name": "initial-cluster-state", "value": "new"}, {"name": "initial-cluster-token", "value": "helmsman-" + b.response.TopologyHash[:16]},
		{"name": "listen-peer-urls", "value": "https://" + h.IP + ":2380"},
		{"name": "listen-client-urls", "value": "https://" + h.IP + ":2379,https://127.0.0.1:2379"},
		{"name": "advertise-client-urls", "value": "https://" + h.IP + ":2379"},
		{"name": "initial-advertise-peer-urls", "value": "https://" + h.IP + ":2380"},
	}
	init := map[string]any{"apiVersion": "kubeadm.k8s.io/v1beta4", "kind": "InitConfiguration", "localAPIEndpoint": map[string]any{"advertiseAddress": h.IP}, "nodeRegistration": b.registration(h)}
	cluster := map[string]any{
		"apiVersion": "kubeadm.k8s.io/v1beta4", "kind": "ClusterConfiguration", "kubernetesVersion": "v" + b.version,
		"etcd": map[string]any{"local": map[string]any{"dataDir": property(h.Node, "dataDir"), "serverCertSANs": []string{h.IP, h.Name}, "peerCertSANs": []string{h.IP, h.Name}, "extraArgs": args}},
	}
	return yamlText(init) + "---\n" + yamlText(cluster)
}
func (b *bundle) addHostConfigs(h host) {
	prefix := "hosts/" + h.Key + "/"
	switch h.Node.Type {
	case "control-plane":
		if h.Key == b.bootstrap.Key {
			b.add(prefix+"kubeadm-init.yaml", "config", h.Node.ID, "0600", b.kubeadmInit(h))
		} else {
			b.add(prefix+"kubeadm-join.yaml.in", "config", h.Node.ID, "0600", b.kubeadmJoin(h))
		}
	case "worker":
		b.add(prefix+"kubeadm-join.yaml.in", "config", h.Node.ID, "0600", b.kubeadmJoin(h))
	case "etcd":
		b.add(prefix+"kubeadm-etcd.yaml", "config", h.Node.ID, "0600", b.etcdConfig(h))
		b.add(prefix+"kubelet-etcd.yaml", "config", h.Node.ID, "0644", yamlText(map[string]any{
			"apiVersion": "kubelet.config.k8s.io/v1beta1", "kind": "KubeletConfiguration",
			"staticPodPath": "/etc/kubernetes/manifests", "cgroupDriver": "systemd", "containerRuntimeEndpoint": socket(h.Runtime),
			"failSwapOn": true, "readOnlyPort": 0, "authentication": map[string]any{"anonymous": map[string]bool{"enabled": false}},
		}))
	}
}
func (b *bundle) step(id, node, hostName, file, title, scope string, stage int, deps []string) {
	b.response.Steps = append(b.response.Steps, api.GenerationStep{
		Id: id, NodeID: node, Host: hostName, ArtifactPath: file, Title: title, Scope: api.GenerationStepScope(scope), Stage: stage, DependsOn: deps,
	})
}
func (b *bundle) generate() error {
	b.addRuntimePlan()
 b.addPKIConfigs()
	if err := b.script("lib/common.sh", "", "common.sh", map[string]any{"Hash": b.response.TopologyHash}); err != nil {
		return err
	}
	if err := b.script("operator/generate-pki.sh", "", "pki.sh", b.context()); err != nil {
		return err
	}
	needsPKI := b.find("etcd") != nil || b.find("registry") != nil || b.find("monitoring") != nil
	if needsPKI {
		b.step("pki", "", "", "operator/generate-pki.sh", "Generate offline TLS certificates", "operator", 0, []string{})
	}
	stages := map[string]int{}
	for _, s := range b.result.Stages {
		for _, id := range s.NodeIDs {
			stages[id] = s.Index + 2
		}
	}
	application := map[string][]string{}
	for _, h := range b.hosts {
		application[h.Node.ID] = append(application[h.Node.ID], "host:"+h.Key+":apply")
	}
	for _, n := range b.graph.Nodes {
		if len(application[n.ID]) == 0 {
			application[n.ID] = []string{"cluster:" + n.ID + ":apply"}
		}
	}
	nodeDeps := map[string][]string{}
	for _, d := range b.result.Dependencies {
		nodeDeps[d.NodeID] = d.DependsOn
	}
	for _, h := range b.hosts {
		prefix := "hosts/" + h.Key + "/"
		b.addHostConfigs(h)
		if h.Key == b.bootstrap.Key {
			if err := b.script(prefix+"refresh-join.sh", h.Node.ID, "refresh-join.sh", b.hostData(h)); err != nil {
				return err
			}
		}
		if err := b.script(prefix+"prepare.sh", h.Node.ID, "prepare.sh", b.hostData(h)); err != nil {
			return err
		}
		deps := []string{}
		if needsPKI {
			deps = append(deps, "pki")
		}
		b.step("host:"+h.Key+":prepare", h.Node.ID, h.IP, prefix+"prepare.sh", "Prepare "+h.Name, "host", 1, deps)
		deps = []string{"host:" + h.Key + ":prepare"}
		for _, id := range nodeDeps[h.Node.ID] {
			deps = append(deps, application[id]...)
		}
		script, action := "join.sh", "join"
		switch h.Node.Type {
		case "control-plane":
			if h.Key == b.bootstrap.Key {
				script, action = "init.sh", "init"
			}
		case "etcd":
			script, action = "etcd.sh", "etcd"
		case "load-balancer":
			script, action = "lb.sh", "lb"
			if err := b.addLoadBalancer(h); err != nil {
				return err
			}
		}
		data := b.hostData(h)
		data["Action"] = action
		if err := b.script(prefix+action+".sh", h.Node.ID, script, data); err != nil {
			return err
		}
		b.step("host:"+h.Key+":apply", h.Node.ID, h.IP, prefix+action+".sh", fmt.Sprintf("%s on %s", action, h.Name), "host", stages[h.Node.ID], deps)
	}
	for _, n := range b.graph.Nodes {
		switch n.Type {
		case "cni", "ingress", "storage", "registry", "dns", "monitoring":
			file, err := b.addClusterComponent(n)
			if err != nil {
				return err
			}
			deps := []string{}
			for _, id := range nodeDeps[n.ID] {
				deps = append(deps, application[id]...)
			}
			b.step("cluster:"+n.ID+":apply", n.ID, b.bootstrap.IP, file, "Install "+string(n.Type), "cluster", stages[n.ID], deps)
			application[n.ID] = []string{"cluster:" + n.ID + ":apply"}
		}
	}
	sortSteps(b.response.Steps)
	finalDeps := []string{}
	stage := 2
	for _, s := range b.response.Steps {
		if s.Scope != "operator" && strings.HasSuffix(s.Id, ":apply") {
			finalDeps = append(finalDeps, s.Id)
		}
		if s.Stage >= stage {
			stage = s.Stage + 1
		}
	}
	if err := b.script("cluster/finalize.sh", "", "finalize.sh", b.context()); err != nil {
		return err
	}
	b.step("finalize", "", b.bootstrap.IP, "cluster/finalize.sh", "Check node readiness and finalize HA services", "cluster", stage, finalDeps)
	if !needsPKI {
		for i := range b.response.Steps {
			b.response.Steps[i].Stage--
		}
	}
	if err := b.script("run.sh", "", "run.sh", b.context()); err != nil {
		return err
	}
	if err := b.script("provision.sh", "", "provision.sh", b.context()); err != nil {
		return err
	}
	if err := b.script("join.sh", "", "join-entry.sh", b.context()); err != nil {
		return err
	}
	if err := b.script("README.md", "", "README.md", b.context()); err != nil {
		return err
	}
	// Documentation is not executable.
	for i := range b.response.Artifacts {
		if b.response.Artifacts[i].Path == "README.md" {
			b.response.Artifacts[i].Kind = "documentation"
			b.response.Artifacts[i].Mode = "0644"
		}
	}
	return nil
}
func sortSteps(steps []api.GenerationStep) {
	slices.SortFunc(steps, func(a, c api.GenerationStep) int {
		if a.Stage != c.Stage {
			return a.Stage - c.Stage
		}
		return strings.Compare(a.Id, c.Id)
	})
}
