package catalog

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/kubedraw/helmsman/backend/shared/api"
)

func graph() *api.Topology {
	return &api.Topology{Nodes: []api.Node{
		{ID: "cp", Type: api.NodeTypeControlPlane, Name: "cp-01"},
		{ID: "worker", Type: api.NodeTypeWorker, Name: "worker-01"},
		{ID: "cni", Type: api.NodeTypeCni, Name: "CNI"},
	}, Edges: []api.Edge{}}
}
func TestCatalogSnapshotAndDefaultsAreConsistent(t *testing.T) {
	first := Snapshot()
	if len(first.Components) != 10 || first.Revision == "" {
		t.Fatal("incomplete catalog")
	}
	encoded, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(encoded); err != nil {
		t.Fatal(err)
	}
	if errors := Validate(graph()); len(errors) != 0 {
		t.Fatalf("catalog defaults are incompatible: %v", errors)
	}
	first.Components[0].Label = "changed"
	first.Components[0].SettingsSchema.Properties["hostname"] = api.SettingSchema{}
	if Snapshot().Components[0].Label == "changed" || DefaultProperty(api.NodeTypeControlPlane, "hostname") == "" {
		t.Fatal("shared definitions mutated")
	}
}
func TestCatalogRejectsInvalidReferencesAndDefaults(t *testing.T) {
	for _, change := range []func(*api.Catalog){
		func(c *api.Catalog) { c.Components = append(c.Components, c.Components[0]) },
		func(c *api.Catalog) { c.Components[0].PropertyOrder = append(c.Components[0].PropertyOrder, "missing") },
		func(c *api.Catalog) { c.Components[0].Requires = []api.NodeType{"not-a-kind"} },
		func(c *api.Catalog) { c.CompatibilityRules[0].AllowedValues = []string{"unsupported"} },
		func(c *api.Catalog) {
			field := c.Components[1].SettingsSchema.Properties["cpu"]
			if err := field.Default.FromSettingSchemaDefault1(0); err != nil {
				t.Error(err)
			}
			c.Components[1].SettingsSchema.Properties["cpu"] = field
		},
		func(c *api.Catalog) { c.Components[0].Versions[0].Version = "unknown" },
	} {
		c := Snapshot()
		change(&c)
		encoded, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Parse(encoded); err == nil {
			t.Fatal("invalid catalog accepted")
		}
	}
}
func TestSettingsLimitsAndExplicitEmptyValues(t *testing.T) {
	cases := []struct {
		node                int
		key, value, message string
	}{
		{1, "cpu", "0", "Minimum"}, {1, "cpu", "4.5", "integer"}, {1, "memory", "Infinity", "integer"},
		{1, "ip", "999.0.0.1", "IPv4"}, {0, "podCidr", "10.0.0.0/33", "CIDR"},
		{0, "hostname", "bad host", "hostname"}, {1, "cpu", "", "required"}, {0, "k8sVersion", "1.31.0", "catalog"},
	}
	for _, tc := range cases {
		t.Run(tc.key+tc.value, func(t *testing.T) {
			topology := graph()
			topology.Nodes[tc.node].Properties = map[string]string{tc.key: tc.value}
			found := false
			for _, err := range Validate(topology) {
				if strings.HasSuffix(err.Field, "."+tc.key) && strings.Contains(err.Message, tc.message) {
					found = true
				}
			}
			if !found {
				t.Fatalf("setting accepted or unhelpful error: %v", Validate(topology))
			}
		})
	}
	topology := graph()
	topology.Nodes[1].Properties = map[string]string{"custom_legacy": "unchanged", "cpu": "4.0"}
	if errors := Validate(topology); len(errors) != 0 {
		t.Fatal(errors)
	}
	if topology.Nodes[1].Properties["custom_legacy"] != "unchanged" {
		t.Fatal("legacy settings changed")
	}
}
func TestVersionsProvidersDependenciesAndEncapsulation(t *testing.T) {
	topology := graph()
	topology.Nodes[0].Properties = map[string]string{"k8sVersion": "v1.36.5"}
	topology.Nodes[2].Properties = map[string]string{"provider": "cilium", "version": "1.20.2", "encapsulation": "vxlan"}
	if errors := Validate(topology); len(errors) != 0 {
		t.Fatal(errors)
	}
	topology.Nodes[0].Properties["k8sVersion"] = "1.37.1"
	if errors := Validate(topology); len(errors) == 0 {
		t.Fatal("Cilium accepted unlisted Kubernetes minor")
	}
	topology.Nodes[0].Properties["k8sVersion"] = "1.36.5"
	topology.Nodes[2].Properties["version"] = "3.33.0"
	if errors := Validate(topology); len(errors) == 0 {
		t.Fatal("Calico release accepted as Cilium")
	}
	topology.Nodes[2].Properties["version"] = "1.20.2"
	topology.Nodes[2].Properties["encapsulation"] = "ipip"
	if errors := Validate(topology); len(errors) == 0 {
		t.Fatal("unsupported encapsulation accepted")
	}
	topology = graph()
	topology.Nodes = topology.Nodes[1:]
	if errors := Validate(topology); len(errors) == 0 {
		t.Fatal("missing dependency accepted")
	}
	topology = graph()
	topology.Nodes = append(topology.Nodes, api.Node{ID: "cp2", Type: api.NodeTypeControlPlane, Name: "cp-02", Properties: map[string]string{"k8sVersion": "1.35.9"}})
	if errors := Validate(topology); len(errors) == 0 {
		t.Fatal("mixed control-plane versions accepted")
	}
}

func TestSharedValidationFixtures(t *testing.T) {
	content, err := os.ReadFile("testdata/validation.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name          string
		Topology      api.Topology
		ExpectedPaths []string `json:"expected_paths"`
	}
	if err := json.Unmarshal(content, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			paths := []string{}
			for _, error := range Validate(&tc.Topology) {
				paths = append(paths, error.Field)
			}
			slices.Sort(paths)
			paths = slices.Compact(paths)
			slices.Sort(tc.ExpectedPaths)
			if !slices.Equal(paths, tc.ExpectedPaths) {
				t.Fatalf("paths=%v want=%v", paths, tc.ExpectedPaths)
			}
		})
	}
}
