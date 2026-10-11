// Package topology analyzes one declared Kubernetes cluster. Graph links describe
// connectivity; application dependencies are derived separately from component roles.
package topology

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/catalog"
)

var allowedTargets = map[api.NodeType][]api.NodeType{
	"load-balancer": {"control-plane"},
	"etcd":          {"control-plane"},
	"cni":           {"control-plane", "worker"},
	"control-plane": {"control-plane", "worker", "ingress", "storage", "registry", "dns", "monitoring"},
	"worker":        {"ingress", "storage", "registry", "dns", "monitoring"},
	"storage":       {"ingress", "registry", "monitoring"},
	"registry":      {"ingress", "monitoring"},
	"dns":           {"ingress", "registry", "monitoring"},
	"ingress":       {"monitoring"},
	"monitoring":    {},
}

type analyzer struct {
	graph      *api.Topology
	result     api.AnalyzeResponse
	byID       map[string]int
	byKind     map[api.NodeType][]int
	incoming   []map[int]bool
	outgoing   [][]int
	validEdges []int
}

func Analyze(graph *api.Topology) api.AnalyzeResponse {
	a := analyzer{
		graph: graph, byID: map[string]int{}, byKind: map[api.NodeType][]int{},
		result: api.AnalyzeResponse{
			Errors: []api.FieldError{}, Warnings: []api.FieldError{},
			NodeOrder: []string{}, Stages: []api.AnalysisStage{}, Dependencies: []api.AnalysisDependency{},
			Ha: api.HAReport{Mode: "stacked"},
		},
	}
	if len(graph.Nodes) > 1000 || len(graph.Edges) > 5000 {
		a.add("topology", "A topology supports at most 1000 nodes and 5000 links.")
		return a.result
	}
	a.result.Errors = append(a.result.Errors, catalog.Validate(graph)...)
	a.indexGraph()
	a.checkCycles()
	a.checkConnections()
	a.checkNetworks()
	a.checkLoadBalancers()
	a.checkHA()
	a.result.Errors = uniqueIssues(a.result.Errors)
	a.result.Warnings = uniqueIssues(a.result.Warnings)
	if len(a.result.Errors) == 0 {
		a.plan()
	}
	a.result.Valid = len(a.result.Errors) == 0
	a.result.Ha.Resilient = a.result.Valid && a.result.Ha.Enabled
	return a.result
}

func Validate(graph *api.Topology) api.ValidateResponse {
	result := Analyze(graph)
	return api.ValidateResponse{Valid: result.Valid, Errors: result.Errors}
}

func (a *analyzer) add(field, message string) {
	a.result.Errors = append(a.result.Errors, api.FieldError{Field: field, Message: message})
}
func (a *analyzer) warn(field, message string) {
	a.result.Warnings = append(a.result.Warnings, api.FieldError{Field: field, Message: message})
}
func nodeField(index int, key string) string {
	return fmt.Sprintf("nodes[%d].properties.%s", index, key)
}
func setting(node api.Node, key string) string {
	if value, present := node.Properties[key]; present {
		return value
	}
	if key == "hostname" {
		return node.Name
	}
	if (key == "ip" || key == "vip") && node.IP != "" {
		return node.IP
	}
	return catalog.DefaultProperty(node.Type, key)
}
func uniqueIssues(issues []api.FieldError) []api.FieldError {
	sort.Slice(issues, func(i, j int) bool {
		if issues[i].Field != issues[j].Field {
			return issues[i].Field < issues[j].Field
		}
		return issues[i].Message < issues[j].Message
	})
	return slices.Compact(issues)
}

func (a *analyzer) indexGraph() {
	a.incoming = make([]map[int]bool, len(a.graph.Nodes))
	a.outgoing = make([][]int, len(a.graph.Nodes))
	for index, node := range a.graph.Nodes {
		a.incoming[index] = map[int]bool{}
		a.byKind[node.Type] = append(a.byKind[node.Type], index)
		if node.ID == "" {
			a.add(fmt.Sprintf("nodes[%d].id", index), "Node ID is required.")
		} else if _, present := a.byID[node.ID]; present {
			a.add(fmt.Sprintf("nodes[%d].id", index), "Node IDs must be unique.")
		} else {
			a.byID[node.ID] = index
		}
	}
	ids := map[string]bool{}
	pairs := map[[2]int]bool{}
	for index, edge := range a.graph.Edges {
		field := fmt.Sprintf("edges[%d]", index)
		if edge.ID == "" || ids[edge.ID] {
			a.add(field+".id", "Link IDs must be nonempty and unique.")
		}
		ids[edge.ID] = true
		source, sourceOK := a.byID[edge.Source]
		target, targetOK := a.byID[edge.Target]
		if !sourceOK {
			a.add(field+".source", "Source node does not exist.")
		}
		if !targetOK {
			a.add(field+".target", "Target node does not exist.")
		}
		if !sourceOK || !targetOK {
			continue
		}
		if source == target {
			a.add(field, "A node cannot link to itself.")
			continue
		}
		pair := [2]int{source, target}
		if pairs[pair] {
			a.add(field, "Duplicate directed link.")
			continue
		}
		pairs[pair] = true
		if !slices.Contains(allowedTargets[a.graph.Nodes[source].Type], a.graph.Nodes[target].Type) {
			a.add(field, fmt.Sprintf("Link %s -> %s is not allowed.", a.graph.Nodes[source].Type, a.graph.Nodes[target].Type))
			continue
		}
		a.incoming[target][source] = true
		a.outgoing[source] = append(a.outgoing[source], target)
		a.validEdges = append(a.validEdges, index)
	}
}

// Tarjan identifies actual cycle members, without labelling downstream nodes as cyclic.
func (a *analyzer) checkCycles() {
	n := len(a.graph.Nodes)
	indices, low, component := make([]int, n), make([]int, n), make([]int, n)
	for i := range indices {
		indices[i], component[i] = -1, -1
	}
	onStack, stack, sizes := make([]bool, n), []int{}, []int{}
	next := 0
	var visit func(int)
	visit = func(node int) {
		indices[node], low[node] = next, next
		next++
		stack = append(stack, node)
		onStack[node] = true
		for _, target := range a.outgoing[node] {
			if indices[target] == -1 {
				visit(target)
				low[node] = min(low[node], low[target])
			} else if onStack[target] {
				low[node] = min(low[node], indices[target])
			}
		}
		if low[node] == indices[node] {
			size := 0
			for {
				member := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onStack[member] = false
				component[member] = len(sizes)
				size++
				if member == node {
					break
				}
			}
			sizes = append(sizes, size)
		}
	}
	for node := range a.graph.Nodes {
		if indices[node] == -1 {
			visit(node)
		}
	}
	for _, index := range a.validEdges {
		edge := a.graph.Edges[index]
		source, target := a.byID[edge.Source], a.byID[edge.Target]
		if component[source] == component[target] && sizes[component[source]] > 1 {
			a.add(fmt.Sprintf("edges[%d]", index), "Directed cycle: remove a link in this cycle.")
		}
	}
}

func (a *analyzer) checkConnections() {
	cp, workers, cnis := a.byKind["control-plane"], a.byKind["worker"], a.byKind["cni"]
	if len(cp) == 0 {
		a.add("nodes", "At least one control-plane is required.")
	}
	if len(workers) == 0 {
		a.add("nodes", "At least one worker is required.")
	}
	if len(cnis) != 1 {
		a.add("nodes", "Exactly one CNI is required for this cluster.")
	}
	for _, kind := range []api.NodeType{"load-balancer", "ingress", "storage", "registry", "dns", "monitoring"} {
		if len(a.byKind[kind]) > 1 {
			a.add("nodes", "Only one logical "+string(kind)+" component is supported.")
		}
	}
	for _, worker := range workers {
		count := 0
		for _, control := range cp {
			if a.incoming[worker][control] {
				count++
			}
		}
		minimum := 1
		if len(cp) > 1 {
			minimum = 2
		}
		if count < minimum {
			a.add(fmt.Sprintf("nodes[%d]", worker), fmt.Sprintf("Worker must link from at least %d distinct control planes.", minimum))
		}
	}
	for _, kind := range []api.NodeType{"load-balancer", "etcd", "cni"} {
		for _, provider := range a.byKind[kind] {
			for _, control := range cp {
				if !a.incoming[control][provider] {
					a.add(fmt.Sprintf("nodes[%d]", provider), "Link this "+string(kind)+" to every control plane.")
					break
				}
			}
		}
	}
	if len(cp) == 0 {
		return
	}
	reachable := make([]bool, len(a.graph.Nodes))
	queue := append([]int{}, cp...)
	for _, control := range cp {
		reachable[control] = true
	}
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		for _, target := range a.outgoing[node] {
			if !reachable[target] {
				reachable[target] = true
				queue = append(queue, target)
			}
		}
	}
	for index, node := range a.graph.Nodes {
		switch node.Type {
		case "ingress", "storage", "registry", "dns", "monitoring":
			if !reachable[index] {
				a.add(fmt.Sprintf("nodes[%d]", index), "Component must be connected to this cluster through a control plane or worker.")
			}
		}
	}
	// Select a deterministic root of the optional control-plane join links.
	roots := []int{}
	for _, control := range cp {
		hasParent := false
		for source := range a.incoming[control] {
			if a.graph.Nodes[source].Type == "control-plane" {
				hasParent = true
			}
		}
		if !hasParent {
			roots = append(roots, control)
		}
	}
	a.sortNodes(roots)
	if len(roots) > 0 {
		a.result.BootstrapNodeID = a.graph.Nodes[roots[0]].ID
	}
}

func (a *analyzer) sortNodes(nodes []int) {
	sort.Slice(nodes, func(i, j int) bool {
		left, right := a.graph.Nodes[nodes[i]], a.graph.Nodes[nodes[j]]
		l, r := strings.ToLower(setting(left, "hostname")), strings.ToLower(setting(right, "hostname"))
		if l != r {
			return l < r
		}
		return left.ID < right.ID
	})
}
