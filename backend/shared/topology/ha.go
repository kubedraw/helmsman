package topology

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/kubedraw/helmsman/backend/shared/api"
)

var domainName = regexp.MustCompile("^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$")

func integer(node api.Node, key string) int {
	number, err := strconv.ParseFloat(setting(node, key), 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) || number < 0 || number > 1048576 || math.Trunc(number) != number {
		return 0
	}
	return int(number)
}

func (a *analyzer) domains(indices []int, required bool) map[string]int {
	counts := map[string]int{}
	for _, index := range indices {
		value := setting(a.graph.Nodes[index], "failureDomain")
		if value == "" {
			if required {
				a.add(nodeField(index, "failureDomain"), "Declare an independent failure domain for HA.")
			}
			continue
		}
		if !domainName.MatchString(value) {
			a.add(nodeField(index, "failureDomain"), "Use a lowercase domain label with letters, digits and hyphens.")
		}
		counts[value]++
	}
	return counts
}

func (a *analyzer) checkHA() {
	cp, workers, etcd, lbs := a.byKind["control-plane"], a.byKind["worker"], a.byKind["etcd"], a.byKind["load-balancer"]
	ha := &a.result.Ha
	ha.Enabled, ha.ControlPlanes = len(cp) > 1, len(cp)
	ha.EtcdMembers = len(cp)
	if len(etcd) > 0 {
		ha.Mode, ha.EtcdMembers = "external", len(etcd)
		for _, index := range etcd {
			if setting(a.graph.Nodes[index], "mode") != "external" {
				a.add(nodeField(index, "mode"), "Separate etcd nodes must use external mode; stacked etcd is embedded in control planes.")
			}
		}
	}
	if ha.EtcdMembers > 0 {
		ha.Quorum = ha.EtcdMembers/2 + 1
		ha.FailureTolerance = ha.EtcdMembers - ha.Quorum
	}
	if ha.EtcdMembers > 7 || (ha.EtcdMembers > 0 && ha.EtcdMembers%2 == 0) {
		a.add("nodes", "The supported etcd quorum has 1, 3, 5 or 7 members.")
	}
	if ha.Enabled && len(cp) < 3 {
		a.add("nodes", "HA requires at least three control planes.")
	}
	if ha.Enabled && ha.EtcdMembers < 3 {
		a.add("nodes", "HA requires at least three etcd members.")
	}
	if ha.Enabled && len(lbs) != 1 {
		a.add("nodes", "HA requires one redundant logical API load-balancer group.")
	}
	if ha.Enabled && len(workers) < 2 {
		a.add("nodes", "HA requires at least two independent workers.")
	}

	cpDomains := a.domains(cp, ha.Enabled)
	workerDomains := a.domains(workers, ha.Enabled)
	memberDomains := cpDomains
	if len(etcd) > 0 {
		memberDomains = a.domains(etcd, ha.Enabled)
	}
	if ha.Enabled {
		for _, count := range memberDomains {
			if count > ha.FailureTolerance {
				a.add("nodes", "Loss of one declared etcd failure domain must preserve quorum.")
				break
			}
		}
		if len(cpDomains) < 2 {
			a.add("nodes", "Control planes must span at least two failure domains.")
		}
		if len(workerDomains) < 2 {
			a.add("nodes", "Workers must span at least two failure domains.")
		}
		// At least one API server and worker must survive any declared domain failure.
		for _, count := range cpDomains {
			if count == len(cp) {
				a.add("nodes", "Loss of one failure domain would remove every API server.")
			}
		}
	}
	if len(lbs) == 1 {
		index := lbs[0]
		node := a.graph.Nodes[index]
		ha.LoadBalancerReplicas = integer(node, "replicas")
		domains := []string{}
		if setting(node, "failureDomains") != "" {
			for _, item := range strings.Split(setting(node, "failureDomains"), ",") {
				domain := strings.TrimSpace(item)
				if !domainName.MatchString(domain) {
					a.add(nodeField(index, "failureDomains"), "Use comma-separated lowercase domain labels.")
				}
				domains = append(domains, domain)
			}
			if len(domains) != ha.LoadBalancerReplicas {
				a.add(nodeField(index, "failureDomains"), "Declare one failure domain per load-balancer replica.")
			}
		}
		if ha.Enabled {
			if ha.LoadBalancerReplicas < 2 {
				a.add(nodeField(index, "replicas"), "HA API endpoint needs at least two load-balancer replicas.")
			}
			unique := map[string]bool{}
			for _, domain := range domains {
				unique[domain] = true
			}
			if len(unique) < 2 {
				a.add(nodeField(index, "failureDomains"), "HA load-balancer replicas must span at least two failure domains.")
			}
		}
	}
	for _, kind := range []api.NodeType{"ingress", "dns", "storage"} {
		for _, index := range a.byKind[kind] {
			replicas := integer(a.graph.Nodes[index], "replicas")
			if replicas > len(workers) {
				a.add(nodeField(index, "replicas"), fmt.Sprintf("%s replicas exceed the available worker count.", kind))
			}
			if ha.Enabled && replicas < 2 {
				a.add(nodeField(index, "replicas"), "HA cluster services need at least two replicas.")
			}
			if ha.Enabled && replicas > len(workerDomains) {
				a.add(nodeField(index, "replicas"), "Declare enough independent worker domains to place each replica.")
			}
		}
	}
	if len(cp) == 1 {
		a.warn("nodes", "Single control plane: the API is a single point of failure.")
	}
	if ha.EtcdMembers == 1 {
		a.warn("nodes", "Single etcd member: no member failure can be tolerated.")
	}
	if ha.Enabled && len(a.byKind["monitoring"]) > 0 {
		a.warn("nodes", "Monitoring availability is not modelled; verify its replicas and persistent storage separately.")
	}
}
