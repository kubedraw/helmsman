package generator

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/catalog"
	analysis "github.com/kubedraw/helmsman/backend/shared/topology"
	"gopkg.in/yaml.v3"
)

func graphFixture(t *testing.T, name string) api.Topology {
	t.Helper()
	body, err := os.ReadFile("../topology/testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var graph api.Topology
	if err = json.Unmarshal(body, &graph); err != nil {
		t.Fatal(err)
	}
	return graph
}
func generateFixture(t *testing.T, graph api.Topology) api.GenerateResponse {
	t.Helper()
	result := analysis.Analyze(&graph)
	if !result.Valid {
		t.Fatal(result.Errors)
	}
	response, issues, err := Generate(graph, result)
	if err != nil || len(issues) > 0 {
		t.Fatalf("generation: %v %v", err, issues)
	}
	content, _ := json.Marshal(response)
	if err = api.ValidateJSON("GenerateResponse", content); err != nil {
		t.Fatal(err)
	}
	return response
}
func filesOf(response api.GenerateResponse) map[string]api.Artifact {
	files := map[string]api.Artifact{}
	for _, f := range response.Artifacts {
		files[f.Path] = f
	}
	return files
}
func firstNode(graph *api.Topology, kind api.NodeType) *api.Node {
	for i := range graph.Nodes {
		if graph.Nodes[i].Type == kind {
			return &graph.Nodes[i]
		}
	}
	panic(kind)
}
func addComponent(graph *api.Topology, kind api.NodeType, settings map[string]string) {
	props := map[string]string{}
	for _, c := range catalog.Snapshot().Components {
		if c.Kind == kind {
			for key, field := range c.SettingsSchema.Properties {
				props[key] = catalog.Default(field)
			}
		}
	}
	for key, value := range settings {
		props[key] = value
	}
	node := api.Node{ID: "addon-" + string(kind), Type: kind, Name: string(kind), Properties: props}
	graph.Nodes = append(graph.Nodes, node)
	worker := firstNode(graph, "worker")
	graph.Edges = append(graph.Edges, api.Edge{ID: worker.ID + "-" + node.ID, Source: worker.ID, Target: node.ID})
}
func allComponents(t *testing.T) api.Topology {
	graph := graphFixture(t, "ha-template")
	addComponent(&graph, "storage", map[string]string{"capacity": "20"})
	addComponent(&graph, "registry", nil)
	addComponent(&graph, "dns", map[string]string{"domain": "cluster.test"})
	addComponent(&graph, "monitoring", nil)
	return graph
}
func decodeYAML(t *testing.T, content string) map[string]any {
	t.Helper()
	var value map[string]any
	if err := yaml.Unmarshal([]byte(content), &value); err != nil {
		t.Fatal(err)
	}
	return value
}
func TestBundleHasOneCanonicalSourceAndDeterministicDependencyPlan(t *testing.T) {
	graph := allComponents(t)
	response := generateFixture(t, graph)
	files := filesOf(response)
	if len(files) != len(response.Artifacts) {
		t.Fatal("duplicate paths")
	}
	if files["hosts/cp-01/kubeadm-init.yaml"].Content != response.KubeadmConfig || files["provision.sh"].Content != response.ProvisionScript || files["join.sh"].Content != response.JoinScript {
		t.Fatal("aliases diverged")
	}
	stages := map[string]int{}
	for _, step := range response.Steps {
		if _, exists := stages[step.Id]; exists {
			t.Fatal("duplicate step")
		}
		stages[step.Id] = step.Stage
		if files[step.ArtifactPath].Kind != "script" {
			t.Fatalf("missing script: %+v", step)
		}
	}
	for _, step := range response.Steps {
		for _, id := range step.DependsOn {
			stage, exists := stages[id]
			if !exists || stage >= step.Stage {
				t.Fatalf("bad dependency %s -> %s", step.Id, id)
			}
		}
	}
	for _, file := range response.Artifacts {
		if file.Sha256 != digest(file.Content) {
			t.Fatal("bad digest")
		}
		if strings.Contains(file.Content, "print init-defaults") {
			t.Fatal("discarded node settings")
		}
	}
	var manifest struct {
		Files []struct{ Path, Sha256 string }
	}
	if err := json.Unmarshal([]byte(files["manifest.json"].Content), &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Files) != len(files)-1 {
		t.Fatal("incomplete inventory")
	}
	slices.Reverse(graph.Nodes)
	slices.Reverse(graph.Edges)
	next := generateFixture(t, graph)
	if !reflect.DeepEqual(response, next) {
		t.Fatal("generation depends on input ordering")
	}
}
func TestNodeSettingsReachKubeadmAndHostPreparation(t *testing.T) {
	graph := graphFixture(t, "ha-template")
	firstNode(&graph, "control-plane").Properties["cri"] = "cri-o"
	worker := firstNode(&graph, "worker")
	worker.Properties["cri"] = "cri-o"
	worker.Properties["cpu"] = "8e0"
	worker.Properties["memory"] = "24"
	worker.Properties["role"] = "gpu"
	addComponent(&graph, "dns", map[string]string{"domain": "kubernetes.test", "replicas": "2"})
	files := filesOf(generateFixture(t, graph))
	documents := strings.Split(files["hosts/cp-01/kubeadm-init.yaml"].Content, "---\n")
	init := decodeYAML(t, documents[0])
	cluster := decodeYAML(t, documents[1])
	kubelet := decodeYAML(t, documents[2])
	registration := init["nodeRegistration"].(map[string]any)
	if registration["name"] != "cp-01" || registration["criSocket"] != "unix:///var/run/crio/crio.sock" || kubelet["cgroupDriver"] != "systemd" {
		t.Fatal(init, kubelet)
	}
	if cluster["networking"].(map[string]any)["dnsDomain"] != "kubernetes.test" {
		t.Fatal(cluster)
	}
	join := decodeYAML(t, files["hosts/worker-01/kubeadm-join.yaml.in"].Content)
	reg := join["nodeRegistration"].(map[string]any)
	if reg["criSocket"] != "unix:///var/run/crio/crio.sock" {
		t.Fatal(reg)
	}
	if _, found := join["controlPlane"]; found {
		t.Fatal("worker was made a control-plane")
	}
	cpJoin := decodeYAML(t, files["hosts/cp-02/kubeadm-join.yaml.in"].Content)
	if cpJoin["controlPlane"].(map[string]any)["localAPIEndpoint"].(map[string]any)["advertiseAddress"] != "10.0.0.11" {
		t.Fatal(cpJoin)
	}
	prepare := files["hosts/worker-01/prepare.sh"].Content
	for _, setting := range []string{"-ge 8", "required=24", "cri-o", "v1.36", "worker-01"} {
		if !strings.Contains(prepare, setting) {
			t.Fatal("missing " + setting)
		}
	}
	args := reg["kubeletExtraArgs"].([]any)
	body, _ := json.Marshal(args)
	if !strings.Contains(string(body), "helmsman.io/workload-role=gpu") || !strings.Contains(string(body), "topology.kubernetes.io/zone=zone-a") {
		t.Fatal(reg)
	}
}
func TestLoadBalancerFilesUsePhysicalMembersAndEveryControlPlane(t *testing.T) {
	graph := graphFixture(t, "ha-template")
	lb := firstNode(&graph, "load-balancer")
	lb.Properties["engine"] = "nginx"
	lb.Properties["port"] = "7.443e3"
	lb.Properties["networkInterface"] = "ens18"
	files := filesOf(generateFixture(t, graph))
	for _, name := range []string{"lb-01-01", "lb-01-02"} {
		nginx := files["hosts/"+name+"/nginx.conf"].Content
		for _, ip := range []string{"10.0.0.10", "10.0.0.11", "10.0.0.12"} {
			if !strings.Contains(nginx, ip+":6443") {
				t.Fatal("backend missing")
			}
		}
		if !strings.Contains(nginx, "listen 7443;") || !strings.Contains(files["hosts/"+name+"/lb.sh"].Content, "ens18") {
			t.Fatal("LB setting ignored")
		}
		config := files["hosts/"+name+"/keepalived.conf.in"].Content
		if !strings.Contains(config, "10.0.0.5/24") || !strings.Contains(config, "unicast_peer") {
			t.Fatal(config)
		}
	}
}
func externalEtcd(t *testing.T) api.Topology {
	graph := graphFixture(t, "ha-template")
	for i, domain := range []string{"zone-a", "zone-b", "zone-c"} {
		node := api.Node{ID: fmt.Sprintf("etcd-%d", i), Type: "etcd", Name: fmt.Sprintf("etcd-%02d", i+1), IP: fmt.Sprintf("10.0.1.%d", i+1), Properties: map[string]string{"mode": "external", "dataDir": "/srv/etcd", "failureDomain": domain}}
		graph.Nodes = append(graph.Nodes, node)
		for _, cp := range graph.Nodes {
			if cp.Type == "control-plane" {
				graph.Edges = append(graph.Edges, api.Edge{ID: node.ID + "-" + cp.ID, Source: node.ID, Target: cp.ID})
			}
		}
	}
	return graph
}
func TestExternalEtcdHasQuorumPKIAndSelectedDataDirectory(t *testing.T) {
	files := filesOf(generateFixture(t, externalEtcd(t)))
	config := strings.Split(files["hosts/etcd-01/kubeadm-etcd.yaml"].Content, "---\n")
	local := decodeYAML(t, config[1])["etcd"].(map[string]any)["local"].(map[string]any)
	if local["dataDir"] != "/srv/etcd" {
		t.Fatal(local)
	}
	args, _ := json.Marshal(local["extraArgs"])
	for _, name := range []string{"etcd-01=https://10.0.1.1:2380", "etcd-02=https://10.0.1.2:2380", "etcd-03=https://10.0.1.3:2380"} {
		if !strings.Contains(string(args), name) {
			t.Fatal(string(args))
		}
	}
	for _, name := range []string{"pki/etcd/etcd-01-peer.ext", "pki/etcd/client.ext", "hosts/etcd-01/kubelet-etcd.yaml"} {
		if _, ok := files[name]; !ok {
			t.Fatal(name)
		}
	}
	if strings.Contains(files["operator/generate-pki.sh"].Content, "cp \"$BUNDLE/secrets/etcd/authority/ca.key\"") {
		t.Fatal("CA key distributed")
	}
	if !strings.Contains(files["hosts/cp-02/join.sh"].Content, "install_external_etcd_client") {
		t.Fatal("external client certificate absent")
	}
}
func TestCNIHelmValuesFollowProviderCIDRAndEncapsulation(t *testing.T) {
	for _, tc := range []struct{ provider, version, mode string }{{"calico", "3.33.0", "ipip"}, {"calico", "3.33.0", "none"}, {"cilium", "1.20.2", "vxlan"}, {"cilium", "1.20.2", "none"}} {
		t.Run(tc.provider+tc.mode, func(t *testing.T) {
			graph := graphFixture(t, "single")
			cni := firstNode(&graph, "cni")
			cni.Properties["provider"] = tc.provider
			cni.Properties["version"] = tc.version
			cni.Properties["encapsulation"] = tc.mode
			cni.Properties["podCidr"] = "172.16.0.0/16"
			firstNode(&graph, "control-plane").Properties["podCidr"] = "172.16.0.0/16"
			files := filesOf(generateFixture(t, graph))
			values := decodeYAML(t, files["cluster/cni/values.yaml"].Content)
			if tc.provider == "calico" {
				pool := values["installation"].(map[string]any)["calicoNetwork"].(map[string]any)["ipPools"].([]any)[0].(map[string]any)
				if pool["cidr"] != "172.16.0.0/16" || pool["encapsulation"] != map[string]string{"ipip": "IPIP", "none": "None"}[tc.mode] {
					t.Fatal(pool)
				}
			} else {
				want := "tunnel"
				if tc.mode == "none" {
					want = "native"
				}
				if values["routingMode"] != want || values["ipv4NativeRoutingCIDR"] != "172.16.0.0/16" {
					t.Fatal(values)
				}
			}
			if !strings.Contains(files["cluster/cni/install.sh"].Content, "--version '"+func() string {
				if tc.provider == "calico" {
					return "v" + tc.version
				}
				return tc.version
			}()+"'") {
				t.Fatal("unpinned CNI")
			}
		})
	}
}
func TestStorageDNSAndEveryRegistryMonitoringVariantGenerate(t *testing.T) {
	for _, backend := range []string{"harbor", "distribution", "zot"} {
		for _, stack := range []string{"kube-prometheus", "grafana-loki", "victoria-metrics"} {
			t.Run(backend+"/"+stack, func(t *testing.T) {
				graph := allComponents(t)
				firstNode(&graph, "registry").Properties["backend"] = backend
				firstNode(&graph, "monitoring").Properties["stack"] = stack
				firstNode(&graph, "monitoring").Properties["retention"] = "7"
				files := filesOf(generateFixture(t, graph))
				if !strings.Contains(files["cluster/storage/storage.yaml"].Content, "20Gi") || !strings.Contains(files["cluster/storage/storage.yaml"].Content, "Retain") {
					t.Fatal("storage settings lost")
				}
				if !strings.Contains(files["cluster/monitoring/values.yaml"].Content, func() string {
					if stack == "grafana-loki" {
						return "168h"
					}
					return "7d"
				}()) {
					t.Fatal("retention lost")
				}
				if !strings.Contains(files["cluster/registry/install.sh"].Content, "helmsman-registry-tls") {
					t.Fatal("insecure registry")
				}
				if backend != "harbor" && !strings.Contains(files["cluster/registry/registry.yaml"].Content, "nodePort: 30500") {
					t.Fatal("registry port lost")
				}
			})
		}
	}
}
func TestGenerationRejectsUnsafeInstallationSettingsWithoutProducingFiles(t *testing.T) {
	graph := externalEtcd(t)
	firstNode(&graph, "etcd").Properties["dataDir"] = "/var/lib/../etcd"
	result := analysis.Analyze(&graph)
	if !result.Valid {
		t.Fatal(result.Errors)
	}
	response, issues, err := Generate(graph, result)
	if err != nil || len(issues) == 0 || len(response.Artifacts) > 0 {
		t.Fatal(response, issues, err)
	}
	graph = graphFixture(t, "single")
	firstNode(&graph, "worker").Properties["legacy"] = "preserved"
	response = generateFixture(t, graph)
	if !slices.ContainsFunc(response.Warnings, func(i api.FieldError) bool { return strings.Contains(i.Field, "legacy") }) {
		t.Fatal("unknown key was silently ignored")
	}
}
func TestGeneratedScriptsHaveValidBashSyntax(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal("Bash is required for generated script checks")
	}
	for _, graph := range []api.Topology{graphFixture(t, "single"), allComponents(t), externalEtcd(t)} {
		response := generateFixture(t, graph)
		for _, file := range response.Artifacts {
			if file.Kind == "script" {
				cmd := exec.Command(bash, "-n")
				cmd.Stdin = strings.NewReader(file.Content)
				if output, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%s: %s %v", file.Path, output, err)
				}
			}
		}
	}
}
func TestJoinCredentialParserRejectsInjectionCrossClusterAndMissingControlPlaneKey(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Ownership and modes are verified on Linux")
	}
	response := generateFixture(t, graphFixture(t, "single"))
	directory := t.TempDir()
	common := filepath.Join(directory, "common.sh")
	if err := os.WriteFile(common, []byte(filesOf(response)["lib/common.sh"].Content), 0600); err != nil {
		t.Error(err)
	}
	valid := "TOKEN=abcdef.0123456789abcdef\nCA_HASH=sha256:" + strings.Repeat("a", 64) + "\nCERTIFICATE_KEY=" + strings.Repeat("b", 64) + "\nTOPOLOGY_HASH=" + response.TopologyHash + "\n"
	for _, tc := range []struct {
		name, content, cp string
		mode              os.FileMode
		ok                bool
	}{
		{"valid", valid, "1", 0600, true}, {"worker", strings.ReplaceAll(valid, strings.Repeat("b", 64), ""), "0", 0600, true},
		{"control-plane", strings.ReplaceAll(valid, strings.Repeat("b", 64), ""), "1", 0600, false},
		{"duplicate", valid + "TOKEN=abcdef.0123456789abcdef\n", "0", 0600, false},
		{"injection", strings.Replace(valid, "abcdef.0123456789abcdef", "$(touch "+filepath.Join(directory, "executed")+")", 1), "0", 0600, false},
		{"other-topology", strings.Replace(valid, response.TopologyHash, strings.Repeat("f", 64), 1), "0", 0600, false},
		{"permissions", valid, "0", 0644, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(directory, tc.name+".env")
			if err := os.WriteFile(file, []byte(tc.content), tc.mode); err != nil {
				t.Error(err)
			}
			cmd := exec.Command("bash", "-c", "source \"$1\"; read_join_credentials \"$2\" \"$3\"", "--", common, file, tc.cp)
			output, err := cmd.CombinedOutput()
			if (err == nil) != tc.ok {
				t.Fatalf("unexpected result: %v %s", err, output)
			}
		})
	}
	if _, err := os.Stat(filepath.Join(directory, "executed")); !os.IsNotExist(err) {
		t.Fatal("credentials executed")
	}
}

func TestOfflinePKIExecutesAndRejectsMismatchedExistingKeys(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux permissions and OpenSSL execution")
	}
	if _, err := exec.LookPath("openssl"); err != nil {
		t.Skip("OpenSSL unavailable")
	}
	graph := externalEtcd(t)
	addComponent(&graph, "registry", nil)
	addComponent(&graph, "monitoring", nil)
	response := generateFixture(t, graph)
	directory := t.TempDir()
	for _, artifact := range response.Artifacts {
		filename := filepath.Join(directory, filepath.FromSlash(artifact.Path))
		if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filename, []byte(artifact.Content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	script := filepath.Join(directory, "operator/generate-pki.sh")
	if output, err := exec.Command("bash", script).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", output, err)
	}
	certificate := filepath.Join(directory, "secrets/registry/tls.crt")
	before, _ := os.ReadFile(certificate)
	if output, err := exec.Command("bash", script).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", output, err)
	}
	after, _ := os.ReadFile(certificate)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("repeat generation rotated an existing certificate")
	}
	for _, pair := range []struct{ file, identity string }{
		{"secrets/registry/tls.crt", "registry.local"},
		{"secrets/etcd/members/etcd-01/server.crt", "etcd-01"},
	} {
		output, err := exec.Command("openssl", "x509", "-in", filepath.Join(directory, pair.file), "-checkhost", pair.identity, "-noout").CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v", output, err)
		}
	}
	info, err := os.Stat(filepath.Join(directory, "secrets/registry/tls.key"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("private key permissions", err)
	}
	wrongKey, err := os.ReadFile(filepath.Join(directory, "secrets/etcd/client/client.key"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(directory, "secrets/registry/tls.key"), wrongKey, 0600); err != nil {
		t.Fatal(err)
	}
	output, err := exec.Command("bash", script).CombinedOutput()
	if err == nil || !strings.Contains(string(output), "does not match") {
		t.Fatalf("accepted mismatched TLS key: %s, %v", output, err)
	}
}

func TestCustomNodeLabelsAreSortedAndValidated(t *testing.T) {
	graph := graphFixture(t, "single")
	worker := firstNode(&graph, "worker")
	worker.Properties["failureDomain"] = "zone-a"
	worker.Labels = map[string]string{"example.com/team": "platform", "environment": "dev"}
	response := generateFixture(t, graph)
	config := filesOf(response)["hosts/worker-01/kubeadm-join.yaml.in"].Content
	if !strings.Contains(config, "environment=dev,example.com/team=platform,helmsman.io/workload-role=") {
		t.Fatal(config)
	}
	hash := response.TopologyHash
	worker.Labels["environment"] = "prod"
	if next := generateFixture(t, graph); next.TopologyHash == hash {
		t.Fatal("labels did not affect revision")
	}
	for key, value := range map[string]string{
		"bad key": "value", "example.com/name": "comma,value", "kubernetes.io/hostname": "forged", "example..com/key": "value",
		"topology.kubernetes.io/zone": "another-zone",
	} {
		worker.Labels = map[string]string{key: value}
		response, issues, err := Generate(graph, analysis.Analyze(&graph))
		if err != nil || len(issues) == 0 || len(response.Artifacts) != 0 || !strings.Contains(issues[0].Field, ".labels.") {
			t.Fatalf("%s: %v %v", key, issues, err)
		}
	}
}

func TestTemplatesProduceUnixLineEndingsOnWindowsCheckouts(t *testing.T) {
	text, err := renderTemplate("script", "#!/usr/bin/env bash\r\nset -euo pipefail\r\nprintf '%s\\n' {{q .Name}}\r\n", map[string]string{"Name": "worker-01"})
	if err != nil || strings.Contains(text, "\r") || !strings.HasSuffix(text, "\n") {
		t.Fatalf("%q: %v", text, err)
	}
}
func TestEtcdDataGuardPreservesExistingFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux filesystem execution")
	}
	directory := t.TempDir()
	common, err := render("common.sh", map[string]string{"Hash": strings.Repeat("a", 64)})
	if err != nil {
		t.Fatal(err)
	}
	helper := filepath.Join(directory, "common.sh")
	if err = os.WriteFile(helper, []byte(common), 0600); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(directory, "data")
	run := func() error {
		return exec.Command("bash", "-c", "source \"$1\"; require_empty_directory \"$2\"", "bash", helper, data).Run()
	}
	if err = run(); err != nil {
		t.Fatal("missing directory rejected", err)
	}
	if err = os.Mkdir(data, 0700); err != nil {
		t.Fatal(err)
	}
	if err = run(); err != nil {
		t.Fatal("empty directory rejected", err)
	}
	marker := filepath.Join(data, "member")
	if err = os.WriteFile(marker, []byte("existing etcd data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = run(); err == nil {
		t.Fatal("nonempty directory accepted")
	}
	content, _ := os.ReadFile(marker)
	if string(content) != "existing etcd data" {
		t.Fatal("existing data changed")
	}
}

func TestRegistryHostCollisionCannotBeHiddenByInputOrder(t *testing.T) {
	graph := allComponents(t)
	firstNode(&graph, "registry").Properties["host"] = "lb-01-01"
	for i := 0; i < 2; i++ {
		response, issues, err := Generate(graph, analysis.Analyze(&graph))
		if err != nil || len(response.Artifacts) != 0 || !slices.ContainsFunc(issues, func(issue api.FieldError) bool { return strings.Contains(issue.Message, "physical host name") }) {
			t.Fatalf("%v %v", issues, err)
		}
		slices.Reverse(graph.Nodes)
	}
}
