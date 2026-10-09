package topology

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/kubedraw/helmsman/backend/shared/api"
)

func fixture(t *testing.T, name string) api.Topology {
	t.Helper()
	body, err := os.ReadFile("testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var graph api.Topology
	if err := json.Unmarshal(body, &graph); err != nil {
		t.Fatal(err)
	}
	return graph
}
func link(graph *api.Topology, source, target string) {
	graph.Edges = append(graph.Edges, api.Edge{ID: source + "-" + target, Source: source, Target: target})
}
func removeNode(graph *api.Topology, id string) {
	graph.Nodes = slices.DeleteFunc(graph.Nodes, func(node api.Node) bool { return node.ID == id })
	graph.Edges = slices.DeleteFunc(graph.Edges, func(edge api.Edge) bool { return edge.Source == id || edge.Target == id })
}
func property(graph *api.Topology, id, key, value string) {
	for index := range graph.Nodes {
		node := &graph.Nodes[index]
		if node.ID == id {
			node.Properties[key] = value
			if key == "ip" || key == "vip" {
				node.IP = value
			}
			if key == "hostname" {
				node.Name = value
			}
		}
	}
}
func externalEtcd(graph *api.Topology, count int) {
	for i := 0; i < count; i++ {
		id := "etcd-" + string(rune('a'+i))
		node := api.Node{ID: id, Type: "etcd", Name: id, IP: "10.0.1." + string(rune('1'+i)), Properties: map[string]string{
			"hostname": id, "mode": "external", "ip": "10.0.1." + string(rune('1'+i)), "failureDomain": "zone-" + string(rune('a'+i)),
		}}
		graph.Nodes = append(graph.Nodes, node)
		for _, cp := range graph.Nodes {
			if cp.Type == "control-plane" {
				link(graph, id, cp.ID)
			}
		}
	}
}
func assertRejected(t *testing.T, graph api.Topology, message string) api.AnalyzeResponse {
	t.Helper()
	result := Analyze(&graph)
	if result.Valid || len(result.NodeOrder) != 0 || len(result.Stages) != 0 || len(result.Dependencies) != 0 || result.Ha.Resilient {
		t.Fatalf("invalid topology has a usable plan: %+v", result)
	}
	if !slices.ContainsFunc(result.Errors, func(issue api.FieldError) bool { return strings.Contains(issue.Message, message) }) {
		t.Fatalf("missing %q: %+v", message, result.Errors)
	}
	return result
}
func TestSingleAndHATopologiesHaveConsistentPlansAndContract(t *testing.T) {
	for _, name := range []string{"single", "ha-template"} {
		t.Run(name, func(t *testing.T) {
			graph := fixture(t, name)
			result := Analyze(&graph)
			if !result.Valid || len(result.NodeOrder) != len(graph.Nodes) {
				t.Fatalf("%+v", result)
			}
			body, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			if err = api.ValidateJSON("AnalyzeResponse", body); err != nil {
				t.Fatalf("%s: %v", body, err)
			}
			position, stages := map[string]int{}, map[string]int{}
			for index, id := range result.NodeOrder {
				position[id] = index
			}
			for _, stage := range result.Stages {
				for _, id := range stage.NodeIDs {
					stages[id] = stage.Index
				}
			}
			for _, entry := range result.Dependencies {
				for _, dependency := range entry.DependsOn {
					if position[dependency] >= position[entry.NodeID] || stages[dependency] >= stages[entry.NodeID] {
						t.Fatalf("dependency out of order: %+v", entry)
					}
				}
			}
			validation := Validate(&graph)
			if !validation.Valid || len(validation.Errors) != 0 {
				t.Fatal(validation)
			}
			if name == "ha-template" {
				if !result.Ha.Resilient || result.Ha.Quorum != 2 || result.Ha.FailureTolerance != 1 || result.Ha.Mode != "stacked" || len(result.Warnings) != 0 || result.BootstrapNodeID != "n2" {
					t.Fatalf("%+v", result)
				}
				deps := map[string][]string{}
				for _, entry := range result.Dependencies {
					deps[entry.NodeID] = entry.DependsOn
				}
				if !slices.Contains(deps["n8"], "n2") || slices.Contains(deps["n2"], "n8") || !slices.Contains(deps["n5"], "n8") || !slices.Contains(deps["n9"], "n7") {
					t.Fatalf("role dependencies do not match bootstrap semantics: %+v", deps)
				}
			} else if result.Ha.Resilient || len(result.Warnings) != 2 {
				t.Fatal("single node quorum must expose its failure risks")
			}
			slices.Reverse(graph.Nodes)
			slices.Reverse(graph.Edges)
			reordered := Analyze(&graph)
			if !reflect.DeepEqual(result.NodeOrder, reordered.NodeOrder) || !reflect.DeepEqual(result.Stages, reordered.Stages) || !reflect.DeepEqual(result.Dependencies, reordered.Dependencies) || result.BootstrapNodeID != reordered.BootstrapNodeID {
				t.Fatal("input order changed the application plan")
			}
		})
	}
}
func TestGraphIntegrityAndCycleDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name, message string
		change        func(*api.Topology)
	}{
		{"duplicate node", "Node IDs", func(g *api.Topology) { g.Nodes = append(g.Nodes, g.Nodes[1]) }},
		{"duplicate edge id", "Link IDs", func(g *api.Topology) { g.Edges[1].ID = g.Edges[0].ID }},
		{"missing source", "Source node", func(g *api.Topology) { g.Edges[0].Source = "missing" }},
		{"missing target", "Target node", func(g *api.Topology) { g.Edges[0].Target = "missing" }},
		{"self link", "itself", func(g *api.Topology) { link(g, "n2", "n2") }},
		{"duplicate pair", "Duplicate directed", func(g *api.Topology) { e := g.Edges[0]; e.ID = "copy"; g.Edges = append(g.Edges, e) }},
		{"wrong direction", "not allowed", func(g *api.Topology) { link(g, "n5", "n2") }},
		{"worker only CNI", "Worker must link", func(g *api.Topology) {
			g.Edges = slices.DeleteFunc(g.Edges, func(e api.Edge) bool { return e.Target == "n5" })
			link(g, "n8", "n5")
		}},
		{"disconnected addon", "connected to this cluster", func(g *api.Topology) {
			g.Edges = slices.DeleteFunc(g.Edges, func(e api.Edge) bool { return e.Target == "n9" })
		}},
		{"missing CNI", "Exactly one CNI", func(g *api.Topology) { removeNode(g, "n8") }},
		{"two CNIs", "Exactly one CNI", func(g *api.Topology) { n := g.Nodes[7]; n.ID = "extra-cni"; g.Nodes = append(g.Nodes, n) }},
		{"cycle", "Directed cycle", func(g *api.Topology) { link(g, "n2", "n3"); link(g, "n3", "n2") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := fixture(t, "ha-template")
			tc.change(&g)
			r := assertRejected(t, g, tc.message)
			if tc.name == "cycle" {
				count := 0
				for _, e := range r.Errors {
					if strings.Contains(e.Message, "Directed cycle") {
						count++
					}
				}
				if count != 2 {
					t.Fatalf("cycle reported for downstream links: %+v", r.Errors)
				}
			}
		})
	}
}
func TestIPAndCIDRChecksRejectAmbiguousAndOverlappingNetworks(t *testing.T) {
	for _, tc := range []struct {
		name, message string
		change        func(*api.Topology)
	}{
		{"root bypass", "Node IP", func(g *api.Topology) { g.Nodes[1].IP = "999.0.0.1" }},
		{"conflicting root", "conflicts", func(g *api.Topology) { g.Nodes[1].IP = "10.0.0.99" }},
		{"missing address", "explicit IPv4", func(g *api.Topology) { delete(g.Nodes[1].Properties, "ip"); g.Nodes[1].IP = "" }},
		{"duplicate address", "already used", func(g *api.Topology) { property(g, "n3", "ip", "10.0.0.10") }},
		{"duplicate hostname", "Host name", func(g *api.Topology) { property(g, "n3", "hostname", "CP-01") }},
		{"loopback", "unicast IPv4", func(g *api.Topology) { property(g, "n3", "ip", "127.0.0.1") }},
		{"IPv6", "IPv4", func(g *api.Topology) { property(g, "n3", "ip", "::1") }},
		{"VIP overlaps pods", "outside every Pod", func(g *api.Topology) { property(g, "n1", "vip", "10.244.1.3") }},
		{"host overlaps services", "outside every Pod", func(g *api.Topology) { property(g, "n5", "ip", "10.96.1.3") }},
		{"CIDR host bits", "without host bits", func(g *api.Topology) { property(g, "n2", "podCidr", "10.244.1.0/16") }},
		{"reserved CIDR", "reserved IPv4", func(g *api.Topology) { property(g, "n2", "podCidr", "127.0.0.0/8") }},
		{"CIDR overlap", "must not overlap", func(g *api.Topology) {
			for _, id := range []string{"n2", "n3", "n4"} {
				property(g, id, "svcCidr", "10.244.0.0/20")
			}
		}},
		{"control network mismatch", "identical cluster CIDRs", func(g *api.Topology) { property(g, "n3", "svcCidr", "10.97.0.0/16") }},
		{"CNI mismatch", "CNI Pod CIDR", func(g *api.Topology) { property(g, "n8", "podCidr", "10.245.0.0/16") }},
		{"service capacity", "at least 16", func(g *api.Topology) { property(g, "n2", "svcCidr", "10.96.0.0/30") }},
		{"node subnet mask", "default /24", func(g *api.Topology) { property(g, "n2", "podCidr", "10.244.0.0/25") }},
		{"pod subnet capacity", "insufficient /24", func(g *api.Topology) {
			for _, id := range []string{"n2", "n3", "n4", "n8"} {
				property(g, id, "podCidr", "10.244.0.0/24")
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) { g := fixture(t, "ha-template"); tc.change(&g); assertRejected(t, g, tc.message) })
	}
}
func TestHAQuorumRedundancyAndFailureDomains(t *testing.T) {
	for _, tc := range []struct {
		name, message string
		change        func(*api.Topology)
	}{
		{"two control planes", "three control planes", func(g *api.Topology) { removeNode(g, "n4") }},
		{"single external etcd", "three etcd", func(g *api.Topology) { externalEtcd(g, 1) }},
		{"even external quorum", "1, 3, 5 or 7", func(g *api.Topology) { externalEtcd(g, 2) }},
		{"explicit stacked node", "Separate etcd", func(g *api.Topology) { externalEtcd(g, 3); property(g, "etcd-a", "mode", "stacked") }},
		{"missing LB", "redundant logical API", func(g *api.Topology) { removeNode(g, "n1") }},
		{"single LB", "two load-balancer replicas", func(g *api.Topology) { property(g, "n1", "replicas", "1") }},
		{"LB domain count", "one failure domain per", func(g *api.Topology) { property(g, "n1", "failureDomains", "zone-a,zone-b,zone-c") }},
		{"LB same domains", "two failure domains", func(g *api.Topology) { property(g, "n1", "failureDomains", "zone-a,zone-a") }},
		{"LB incomplete fanout", "every control plane", func(g *api.Topology) {
			g.Edges = slices.DeleteFunc(g.Edges, func(e api.Edge) bool { return e.Source == "n1" && e.Target == "n4" })
		}},
		{"etcd incomplete fanout", "every control plane", func(g *api.Topology) {
			externalEtcd(g, 3)
			g.Edges = slices.DeleteFunc(g.Edges, func(e api.Edge) bool { return e.Source == "etcd-a" && e.Target == "n4" })
		}},
		{"missing domain", "independent failure domain", func(g *api.Topology) { property(g, "n3", "failureDomain", "") }},
		{"lost quorum domain", "preserve quorum", func(g *api.Topology) { property(g, "n3", "failureDomain", "zone-a") }},
		{"workers same domain", "Workers must span", func(g *api.Topology) {
			property(g, "n6", "failureDomain", "zone-a")
			property(g, "n7", "failureDomain", "zone-a")
		}},
		{"one ingress replica", "two replicas", func(g *api.Topology) { property(g, "n9", "replicas", "1") }},
		{"too many ingress replicas", "worker count", func(g *api.Topology) { property(g, "n9", "replicas", "4") }},
	} {
		t.Run(tc.name, func(t *testing.T) { g := fixture(t, "ha-template"); tc.change(&g); assertRejected(t, g, tc.message) })
	}
	g := fixture(t, "ha-template")
	externalEtcd(&g, 3)
	r := Analyze(&g)
	if !r.Valid || r.Ha.Mode != "external" || !r.Ha.Resilient || r.Ha.Quorum != 2 {
		t.Fatalf("%+v", r)
	}
	for _, entry := range r.Dependencies {
		if entry.NodeID == "n2" && (!slices.Contains(entry.DependsOn, "etcd-a") || !slices.Contains(entry.DependsOn, "etcd-c")) {
			t.Fatal(entry)
		}
	}
}
func TestInputLimitsPreventUnboundedAnalysis(t *testing.T) {
	assertRejected(t, api.Topology{Nodes: make([]api.Node, 1001)}, "at most 1000")
}

func TestPlanSnapshotUsedByBrowserFixturesMatchesGoAnalysis(t *testing.T) {
	for _, name := range []string{"single", "ha-template"} {
		graph := fixture(t, name)
		body, err := os.ReadFile("testdata/" + name + "-analysis.json")
		if err != nil {
			t.Fatal(err)
		}
		var expected api.AnalyzeResponse
		if err = json.Unmarshal(body, &expected); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(expected, Analyze(&graph)) {
			t.Fatal("server/browser fixture drift: " + name)
		}
	}
}
func TestMoreThanThreeControlPlanesAndIndependentExternalQuorum(t *testing.T) {
	for _, external := range []bool{false, true} {
		g := fixture(t, "ha-template")
		count := 2
		if external {
			externalEtcd(&g, 3)
			count = 1
		}
		for i := 0; i < count; i++ {
			n := g.Nodes[1]
			properties := map[string]string{}
			for key, value := range n.Properties {
				properties[key] = value
			}
			n.Properties = properties
			n.ID = "cp-extra-" + string(rune('d'+i))
			n.Name = "cp-0" + string(rune('4'+i))
			n.IP = "10.0.0.1" + string(rune('3'+i))
			n.Properties["hostname"], n.Properties["ip"], n.Properties["failureDomain"] = n.Name, n.IP, "zone-"+string(rune('d'+i))
			g.Nodes = append(g.Nodes, n)
			link(&g, "n1", n.ID)
			link(&g, "n8", n.ID)
			for _, worker := range []string{"n5", "n6", "n7"} {
				link(&g, n.ID, worker)
			}
			for _, etcd := range g.Nodes {
				if etcd.Type == "etcd" {
					link(&g, etcd.ID, n.ID)
				}
			}
		}
		result := Analyze(&g)
		if !result.Valid || !result.Ha.Resilient {
			t.Fatalf("%+v", result)
		}
		if external && (result.Ha.ControlPlanes != 4 || result.Ha.EtcdMembers != 3) {
			t.Fatal(result.Ha)
		}
		if !external && (result.Ha.ControlPlanes != 5 || result.Ha.Quorum != 3) {
			t.Fatal(result.Ha)
		}
	}
}

func TestNumericPortsAreRenderedAsCanonicalTCPPorts(t *testing.T) {
	for _, port := range []string{"6443", "6443.0", "6.443e3"} {
		graph := fixture(t, "single")
		property(&graph, "lb", "port", port)
		result := Analyze(&graph)
		if !result.Valid || result.ApiEndpoint != "10.0.0.5:6443" {
			t.Fatal(result)
		}
	}
}
