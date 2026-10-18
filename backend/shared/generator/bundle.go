// Package generator is the only source of installation files and their execution plan.
package generator

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"text/template"

	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/catalog"
	analysis "github.com/kubedraw/helmsman/backend/shared/topology"
	"gopkg.in/yaml.v3"
)

//go:embed templates/*
var templates embed.FS

const helmVersion = "v3.22.0"
const containerdVersion = "2.4.1"
const runcVersion = "1.5.2"

type host struct {
	Node                   api.Node
	Key, Name, IP, Runtime string
	Member                 int
}
type bundle struct {
	graph                                    api.Topology
	result                                   api.AnalyzeResponse
	response                                 api.GenerateResponse
	hosts                                    []host
	bootstrap                                host
	version, minor, registryHost, registryIP string
}

func property(node api.Node, key string) string {
	if value, ok := node.Properties[key]; ok {
		return value
	}
	if key == "hostname" {
		return node.Name
	}
	if key == "ip" && node.IP != "" {
		return node.IP
	}
	if key == "vip" && node.IP != "" {
		return node.IP
	}
	return catalog.DefaultProperty(node.Type, key)
}
func number(node api.Node, key string) int {
	value, _ := strconv.ParseFloat(property(node, key), 64)
	return int(value)
}
func digest(content string) string {
	value := sha256.Sum256([]byte(content))
	return hex.EncodeToString(value[:])
}
func quote(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'" }
func yamlText(value any) string {
	content, err := yaml.Marshal(value)
	if err != nil {
		panic(err)
	} // Only internal map/slice/scalar values are accepted.
	return string(content)
}
func render(name string, data any) (string, error) {
	body, err := templates.ReadFile("templates/" + name)
	if err != nil {
		return "", err
	}
	return renderTemplate(name, string(body), data)
}
func renderTemplate(name, body string, data any) (string, error) {
	t, err := template.New(name).Funcs(template.FuncMap{"q": quote}).Option("missingkey=error").Parse(strings.ReplaceAll(body, "\r\n", "\n"))
	if err != nil {
		return "", err
	}
	var output bytes.Buffer
	if err = t.Execute(&output, data); err != nil {
		return "", err
	}
	return output.String(), nil
}
func normalize(input api.Topology, result api.AnalyzeResponse) api.Topology {
	graph := analysis.Ordered(&input, result)
	definitions := map[api.NodeType]api.CatalogComponent{}
	for _, c := range catalog.Snapshot().Components {
		definitions[c.Kind] = c
	}
	for i := range graph.Nodes {
		old := graph.Nodes[i]
		properties := map[string]string{}
		for key, value := range old.Properties {
			properties[key] = value
		}
		for key, field := range definitions[old.Type].SettingsSchema.Properties {
			value := property(old, key)
			if field.Type == api.Integer {
				n, _ := strconv.ParseFloat(value, 64)
				value = strconv.Itoa(int(n))
			}
			if key == definitions[old.Type].VersionField {
				value = strings.TrimPrefix(value, "v")
			}
			if key == "hostname" {
				value = strings.ToLower(value)
			}
			properties[key] = value
		}
		graph.Nodes[i] = api.Node{ID: old.ID, Type: old.Type, Name: old.Name, IP: old.IP, Properties: properties, Labels: old.Labels}
	}
	graph.Edges = append([]api.Edge{}, graph.Edges...)
	sort.Slice(graph.Edges, func(i, j int) bool { return graph.Edges[i].ID < graph.Edges[j].ID })
	return graph
}
func (b *bundle) add(name, kind, node, mode, content string) {
	b.response.Artifacts = append(b.response.Artifacts, api.Artifact{
		Path: name, Kind: api.ArtifactKind(kind), NodeID: node, Mode: api.ArtifactMode(mode), Content: content, Sha256: digest(content),
	})
}
func (b *bundle) script(name, node, tpl string, data any) error {
	content, err := render(tpl, data)
	if err != nil {
		return err
	}
	b.add(name, "script", node, "0700", content)
	return nil
}
func hostKey(name string) string { return strings.ToLower(name) }
func (b *bundle) members(kind api.NodeType) []api.Node {
	nodes := []api.Node{}
	for _, n := range b.graph.Nodes {
		if n.Type == kind {
			nodes = append(nodes, n)
		}
	}
	return nodes
}
func (b *bundle) find(kind api.NodeType) *api.Node {
	for i := range b.graph.Nodes {
		if b.graph.Nodes[i].Type == kind {
			return &b.graph.Nodes[i]
		}
	}
	return nil
}
func (b *bundle) hostData(h host) map[string]any {
	return map[string]any{
		"Host": h, "Hash": b.response.TopologyHash, "Version": b.version, "Minor": b.minor,
		"HelmVersion": helmVersion, "ContainerdVersion": containerdVersion, "RuncVersion": runcVersion,
		"Socket": socket(h.Runtime), "Bootstrap": h.Key == b.bootstrap.Key,
		"ExternalEtcd": len(b.members("etcd")) > 0, "Storage": b.find("storage") != nil,
		"RegistryHost": b.registryHost, "RegistryIP": b.registryIP, "HA": b.result.Ha.Enabled, "RegistryBackend": func() string {
			if n := b.find("registry"); n != nil {
				return property(*n, "backend")
			}
			return ""
		}(),
		"CPU": number(h.Node, "cpu"), "Memory": number(h.Node, "memory"),
	}
}
func socket(runtime string) string {
	if runtime == "cri-o" {
		return "unix:///var/run/crio/crio.sock"
	}
	return "unix:///run/containerd/containerd.sock"
}

// Generate is pure: secrets, bootstrap tokens and certificates are created only at execution time.
func Generate(input api.Topology, result api.AnalyzeResponse) (api.GenerateResponse, []api.FieldError, error) {
	return generate(input, result, nil)
}

// GenerateProject uses the same files and includes saved-project provenance in the manifest.
func GenerateProject(input api.Topology, result api.AnalyzeResponse, source api.BundleProjectRef) (api.GenerateResponse, []api.FieldError, error) {
	id, err := uuid.Parse(source.ID)
	if err != nil || source.Revision < 1 {
		return api.GenerateResponse{}, nil, fmt.Errorf("invalid project source")
	}
	source.ID = id.String()
	return generate(input, result, &source)
}
func generate(input api.Topology, result api.AnalyzeResponse, source *api.BundleProjectRef) (api.GenerateResponse, []api.FieldError, error) {
	if !result.Valid {
		return api.GenerateResponse{}, result.Errors, nil
	}
	issues := generationIssues(input)
	if len(issues) > 0 {
		return api.GenerateResponse{}, issues, nil
	}
	graph := normalize(input, result)
	canonical, err := json.Marshal(graph)
	if err != nil {
		return api.GenerateResponse{}, nil, err
	}
	b := bundle{graph: graph, result: result, response: api.GenerateResponse{
		BundleVersion: "1", CatalogRevision: catalog.Snapshot().Revision, TopologyHash: digest(string(canonical)),
		Artifacts: []api.Artifact{}, Steps: []api.GenerationStep{}, Warnings: append([]api.FieldError{}, result.Warnings...),
	}}
	cp := b.find("control-plane")
	b.version = property(*cp, "k8sVersion")
	b.minor = strings.Join(strings.Split(b.version, ".")[:2], ".")
	for _, n := range graph.Nodes {
		switch n.Type {
		case "control-plane", "worker", "etcd":
			name := property(n, "hostname")
			h := host{Node: n, Key: hostKey(name), Name: name, IP: analysis.Address(n), Runtime: property(n, "cri")}
			b.hosts = append(b.hosts, h)
			if n.ID == result.BootstrapNodeID {
				b.bootstrap = h
			}
		case "load-balancer":
			for i, ip := range strings.Split(property(n, "memberIps"), ",") {
				name := property(n, "hostname")
				if number(n, "replicas") > 1 {
					name = fmt.Sprintf("%s-%02d", name, i+1)
				}
				b.hosts = append(b.hosts, host{Node: n, Key: hostKey(name), Name: name, IP: strings.TrimSpace(ip), Member: i})
			}
		}
	}
	sort.Slice(b.hosts, func(i, j int) bool { return b.hosts[i].Key < b.hosts[j].Key })
	if registry := b.find("registry"); registry != nil {
		b.registryHost = property(*registry, "host")
		b.registryIP = analysis.Address(b.members("worker")[0])
	}
	for index, n := range input.Nodes {
		for key := range n.Properties {
			known := false
			for _, c := range catalog.Snapshot().Components {
				if c.Kind == n.Type {
					_, known = c.SettingsSchema.Properties[key]
					break
				}
			}
			if !known {
				b.response.Warnings = append(b.response.Warnings, api.FieldError{Field: fmt.Sprintf("nodes[%d].properties.%s", index, key), Message: "Legacy setting is preserved but is not used by the installation generator."})
			}
		}
	}
	if err = b.generate(); err != nil {
		return api.GenerateResponse{}, nil, err
	}
	sort.Slice(b.response.Artifacts, func(i, j int) bool { return b.response.Artifacts[i].Path < b.response.Artifacts[j].Path })
	slices.SortFunc(b.response.Warnings, func(x, y api.FieldError) int {
		if x.Field != y.Field {
			return strings.Compare(x.Field, y.Field)
		}
		return strings.Compare(x.Message, y.Message)
	})
	manifest := map[string]any{"bundle_version": "1", "topology_hash": b.response.TopologyHash, "catalog_revision": b.response.CatalogRevision, "steps": b.response.Steps, "warnings": b.response.Warnings, "files": b.response.Artifacts}
	// Avoid duplicating file content inside the manifest.
	entries := []map[string]string{}
	for _, a := range b.response.Artifacts {
		entries = append(entries, map[string]string{"path": a.Path, "mode": string(a.Mode), "sha256": a.Sha256, "node_id": a.NodeID})
	}
	manifest["files"] = entries
	if source != nil {
		manifest["project"] = source
	}
	data, _ := json.MarshalIndent(manifest, "", "  ")
	b.add("manifest.json", "config", "", "0644", string(data)+"\n")
	for _, a := range b.response.Artifacts {
		switch a.Path {
		case "hosts/" + b.bootstrap.Key + "/kubeadm-init.yaml":
			b.response.KubeadmConfig = a.Content
		case "provision.sh":
			b.response.ProvisionScript = a.Content
		case "join.sh":
			b.response.JoinScript = a.Content
		}
	}
	return b.response, nil, nil
}

func generationIssues(graph api.Topology) []api.FieldError {
	issues := []api.FieldError{}
	names := map[string]bool{}
	for _, n := range graph.Nodes {
		switch n.Type {
		case "worker", "control-plane", "etcd":
			names[strings.ToLower(property(n, "hostname"))] = true
		}
	}
	storage, ingress := false, false
	for _, node := range graph.Nodes {
		storage = storage || node.Type == "storage"
		ingress = ingress || node.Type == "ingress"
	}
	registryNames := map[string]bool{}
	for name := range names {
		registryNames[name] = true
	}
	for _, node := range graph.Nodes {
		if node.Type == "load-balancer" {
			for member := 0; member < number(node, "replicas"); member++ {
				name := strings.ToLower(property(node, "hostname"))
				if number(node, "replicas") > 1 {
					name = fmt.Sprintf("%s-%02d", name, member+1)
				}
				registryNames[name] = true
			}
		}
	}
	clusterVersion := ""
	for _, n := range graph.Nodes {
		if n.Type == "control-plane" {
			clusterVersion = strings.TrimPrefix(property(n, "k8sVersion"), "v")
			break
		}
	}
	for i, n := range graph.Nodes {
		add := func(key, message string) {
			issues = append(issues, api.FieldError{Field: fmt.Sprintf("nodes[%d].properties.%s", i, key), Message: message})
		}
		managed := nodeLabels(api.Node{Type: n.Type, Properties: n.Properties}, storage)
		for key, value := range n.Labels {
			message := labelIssue(key, value)
			if n.Type != "control-plane" && n.Type != "worker" {
				message = "Kubernetes labels can be installed only on control-plane and worker nodes."
			}
			if expected, exists := managed[key]; exists && expected != value {
				message = "Label conflicts with a managed role, failure domain or storage setting."
			}
			if message != "" {
				issues = append(issues, api.FieldError{Field: fmt.Sprintf("nodes[%d].labels.%s", i, key), Message: message})
			}
		}
		if n.Type == "load-balancer" {
			base := strings.ToLower(property(n, "hostname"))
			for member := 0; member < number(n, "replicas"); member++ {
				name := base
				if number(n, "replicas") > 1 {
					name = fmt.Sprintf("%s-%02d", base, member+1)
				}
				if len(name) > 63 || names[name] {
					add("hostname", "Expanded load-balancer hostname must be unique and at most 63 characters.")
				}
				names[name] = true
			}
		}
		if n.Type == "ingress" && property(n, "tls") == "cert-manager" && strings.HasPrefix(clusterVersion, "1.37.") {
			add("tls", "Pinned cert-manager 1.21 supports Kubernetes up to 1.36; select manual or none for Kubernetes 1.37.")
		}
		if n.Type == "registry" {
			if port := number(n, "port"); ingress && (port == 30080 || port == 30443) {
				add("port", "Registry NodePort conflicts with an ingress NodePort.")
			}
			if registryNames[strings.ToLower(property(n, "host"))] {
				add("host", "Registry DNS name conflicts with a physical host name.")
			}
		}
		if n.Type == "etcd" {
			dir := property(n, "dataDir")
			if !strings.HasPrefix(dir, "/") || dir == "/" || path.Clean(dir) != dir || strings.ContainsAny(dir, "\r\n\x00") || !regexp.MustCompile("^/[a-zA-Z0-9_./-]+$").MatchString(dir) {
				add("dataDir", "Use a clean absolute Linux data directory outside the filesystem root.")
			}
		}
	}
	return issues
}
