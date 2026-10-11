package topology

import (
	"github.com/kubedraw/helmsman/backend/shared/api"
	"slices"
	"testing"
)

func TestPhysicalLoadBalancerAddressesAreValidatedBeforeProducingAPlan(t *testing.T) {
	for _, tc := range []struct{ name, key, value, message string }{
		{"count", "memberIps", "10.0.0.6", "one physical"},
		{"duplicate", "memberIps", "10.0.0.6,10.0.0.6", "conflicts"},
		{"VIP", "memberIps", "10.0.0.5,10.0.0.7", "conflicts"},
		{"control plane", "memberIps", "10.0.0.10,10.0.0.7", "conflicts"},
		{"invalid", "memberIps", "127.0.0.1,10.0.0.7", "unicast IPv4"},
		{"subnet", "memberIps", "10.0.1.6,10.0.0.7", "share"},
		{"pod range", "memberIps", "10.244.1.6,10.0.0.7", "overlaps podCidr"},
		{"broadcast", "memberIps", "10.0.0.255,10.0.0.7", "broadcast"},
		{"network VIP", "vip", "10.0.0.0", "broadcast"},
		{"interface", "networkInterface", "ens18;touch", "Linux interface"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			graph := fixture(t, "ha-template")
			property(&graph, "n1", tc.key, tc.value)
			assertRejected(t, graph, tc.message)
		})
	}
	graph := fixture(t, "ha-template")
	property(&graph, "n1", "memberIps", " 10.0.0.6 , 10.0.0.7 ")
	property(&graph, "n1", "networkInterface", "ens18.10")
	if result := Analyze(&graph); !result.Valid {
		t.Fatal(result.Errors)
	}
}

func TestRootAddressesAndStoragePrerequisitesArePreserved(t *testing.T) {
	graph := fixture(t, "ha-template")
	for i := range graph.Nodes {
		delete(graph.Nodes[i].Properties, "ip")
		delete(graph.Nodes[i].Properties, "vip")
	}
	worker := "n5"
	for _, kind := range []api.NodeType{"storage", "registry", "monitoring"} {
		id := string(kind)
		graph.Nodes = append(graph.Nodes, api.Node{ID: id, Type: kind, Name: id, Properties: map[string]string{}})
		link(&graph, worker, id)
	}
	result := Analyze(&graph)
	if !result.Valid {
		t.Fatal(result.Errors)
	}
	stages := map[string]int{}
	for _, stage := range result.Stages {
		for _, id := range stage.NodeIDs {
			stages[id] = stage.Index
		}
	}
	for _, entry := range result.Dependencies {
		if entry.NodeID == "registry" || entry.NodeID == "monitoring" {
			if !slices.Contains(entry.DependsOn, "storage") || stages[entry.NodeID] <= stages["storage"] {
				t.Fatal("storage must be installed before consumers", entry)
			}
		}
	}
}
