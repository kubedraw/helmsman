package generator

import (
	"regexp"
	"sort"
	"strings"

	"github.com/kubedraw/helmsman/backend/shared/api"
)

var labelPart = regexp.MustCompile("^[A-Za-z0-9]([A-Za-z0-9_.-]*[A-Za-z0-9])?$")
var dnsPart = regexp.MustCompile("^[a-z0-9]([a-z0-9-]*[a-z0-9])?$")

func labelIssue(key, value string) string {
	parts := strings.Split(key, "/")
	name := parts[len(parts)-1]
	if len(parts) > 2 || len(name) > 63 || !labelPart.MatchString(name) || len(value) > 63 || (value != "" && !labelPart.MatchString(value)) {
		return "Use a valid Kubernetes label name and value (at most 63 characters)."
	}
	if len(parts) == 2 {
		if len(parts[0]) > 253 {
			return "Label DNS prefix is too long."
		}
		for _, part := range strings.Split(parts[0], ".") {
			if len(part) > 63 || !dnsPart.MatchString(part) {
				return "Use a valid lowercase DNS prefix for the label."
			}
		}
		if parts[0] == "kubernetes.io" || parts[0] == "k8s.io" || strings.HasSuffix(parts[0], ".kubernetes.io") || strings.HasSuffix(parts[0], ".k8s.io") {
			if key != "topology.kubernetes.io/zone" {
				return "Reserved Kubernetes labels cannot be set by this installer."
			}
		}
	}
	return ""
}
func nodeLabels(node api.Node, storage bool) map[string]string {
	labels := map[string]string{}
	for key, value := range node.Labels {
		labels[key] = value
	}
	if domain := property(node, "failureDomain"); domain != "" {
		labels["topology.kubernetes.io/zone"] = domain
	}
	if node.Type == "worker" {
		labels["helmsman.io/workload-role"] = property(node, "role")
		if storage {
			labels["node.longhorn.io/create-default-disk"] = "true"
		}
	}
	return labels
}
func sortedLabels(labels map[string]string) []string {
	keys := make([]string, 0, len(labels))
	for key := range labels {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]string, 0, len(keys))
	for _, key := range keys {
		result = append(result, key+"="+labels[key])
	}
	return result
}
