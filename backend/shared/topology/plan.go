package topology

import "github.com/kubedraw/helmsman/backend/shared/api"

func (a *analyzer) plan() {
	dependencies := make([]map[int]bool, len(a.graph.Nodes))
	for index := range dependencies {
		dependencies[index] = map[int]bool{}
	}
	depend := func(node, prerequisite int) {
		if node != prerequisite {
			dependencies[node][prerequisite] = true
		}
	}
	bootstrap, present := a.byID[a.result.BootstrapNodeID]
	if !present {
		a.add("nodes", "Cannot select a bootstrap control plane.")
		return
	}
	cp, workers, cnis := a.byKind["control-plane"], a.byKind["worker"], a.byKind["cni"]
	for _, control := range cp {
		for _, lb := range a.byKind["load-balancer"] {
			depend(control, lb)
		}
		for _, etcd := range a.byKind["etcd"] {
			depend(control, etcd)
		}
		if control != bootstrap {
			depend(control, bootstrap)
		}
	}
	for _, cni := range cnis {
		depend(cni, bootstrap) // Network connectivity is not a bootstrap prerequisite.
	}
	for _, worker := range workers {
		for source := range a.incoming[worker] {
			if a.graph.Nodes[source].Type == "control-plane" {
				depend(worker, source)
			}
		}
		for _, cni := range cnis {
			depend(worker, cni)
		}
	}
	for index, node := range a.graph.Nodes {
		switch node.Type {
		case "ingress", "storage", "registry", "dns", "monitoring":
			depend(index, bootstrap)
			if node.Type == "registry" || node.Type == "monitoring" {
				for _, storage := range a.byKind["storage"] {
					depend(index, storage)
				}
			}
			for _, worker := range workers {
				depend(index, worker)
			}
			for _, cni := range cnis {
				depend(index, cni)
			}
		}
	}
	for _, index := range a.validEdges {
		edge := a.graph.Edges[index]
		source, target := a.byID[edge.Source], a.byID[edge.Target]
		switch a.graph.Nodes[source].Type {
		case "control-plane", "worker", "storage", "registry", "dns", "ingress":
			depend(target, source)
		}
	}
	remaining := make(map[int]bool, len(a.graph.Nodes))
	for index := range a.graph.Nodes {
		remaining[index] = true
	}
	stages := []api.AnalysisStage{}
	order := []string{}
	for len(remaining) > 0 {
		ready := []int{}
		for node := range remaining {
			blocked := false
			for prerequisite := range dependencies[node] {
				if remaining[prerequisite] {
					blocked = true
					break
				}
			}
			if !blocked {
				ready = append(ready, node)
			}
		}
		if len(ready) == 0 {
			a.add("nodes", "Application dependencies contain a cycle; no partial plan was produced.")
			return
		}
		a.sortNodes(ready)
		ids := make([]string, 0, len(ready))
		for _, node := range ready {
			ids = append(ids, a.graph.Nodes[node].ID)
			order = append(order, a.graph.Nodes[node].ID)
			delete(remaining, node)
		}
		stages = append(stages, api.AnalysisStage{Index: len(stages), NodeIDs: ids})
	}
	entries := make([]api.AnalysisDependency, 0, len(order))
	for _, id := range order {
		prerequisites := []int{}
		for index := range dependencies[a.byID[id]] {
			prerequisites = append(prerequisites, index)
		}
		a.sortNodes(prerequisites)
		ids := make([]string, 0, len(prerequisites))
		for _, index := range prerequisites {
			ids = append(ids, a.graph.Nodes[index].ID)
		}
		entries = append(entries, api.AnalysisDependency{NodeID: id, DependsOn: ids})
	}
	a.result.Dependencies, a.result.Stages, a.result.NodeOrder = entries, stages, order
}

// Ordered returns the effective graph in analyzed application order. It does not mutate input.
func Ordered(graph *api.Topology, result api.AnalyzeResponse) api.Topology {
	byID := make(map[string]api.Node, len(graph.Nodes))
	for _, node := range graph.Nodes {
		byID[node.ID] = node
	}
	ordered := *graph
	ordered.Nodes = make([]api.Node, 0, len(result.NodeOrder))
	for _, id := range result.NodeOrder {
		ordered.Nodes = append(ordered.Nodes, byID[id])
	}
	return ordered
}
