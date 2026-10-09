// Package catalog owns the versioned component definitions used by the API and validation.
package catalog

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/kubedraw/helmsman/backend/shared/api"
)

//go:embed catalog.json
var specification []byte

var current = mustLoad(specification)
var hostname = regexp.MustCompile("^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(?:\\.[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$")
var decimal = regexp.MustCompile("^[+-]?(?:[0-9]+(?:\\.[0-9]*)?|\\.[0-9]+)(?:[eE][+-]?[0-9]+)?$")

func mustLoad(content []byte) api.Catalog {
	value, err := Parse(content)
	if err != nil {
		panic(fmt.Sprintf("invalid embedded catalog: %v", err))
	}
	return value
}

// Snapshot returns independent DTOs; callers cannot change the process-wide definitions.
func Snapshot() api.Catalog {
	var value api.Catalog
	if err := json.Unmarshal(specification, &value); err != nil {
		panic(err)
	}
	return value
}

func Parse(content []byte) (api.Catalog, error) {
	var value api.Catalog
	if err := api.ValidateJSON("Catalog", content); err != nil {
		return value, err
	}
	if err := json.Unmarshal(content, &value); err != nil {
		return value, err
	}
	byKind := map[api.NodeType]api.CatalogComponent{}
	for _, component := range value.Components {
		if _, exists := byKind[component.Kind]; exists {
			return value, fmt.Errorf("duplicate component %s", component.Kind)
		}
		byKind[component.Kind] = component
		seen := map[string]bool{}
		for _, key := range component.PropertyOrder {
			field, exists := component.SettingsSchema.Properties[key]
			if !exists || seen[key] {
				return value, fmt.Errorf("invalid property order in %s", component.Kind)
			}
			seen[key] = true
			if (field.Type == api.Integer && field.Format != "") || (field.Type == api.Integer && len(field.Enum) > 0) {
				return value, fmt.Errorf("unsupported setting schema %s.%s", component.Kind, key)
			}
			if err := validateField(field, Default(field)); err != "" {
				return value, fmt.Errorf("invalid default %s.%s: %s", component.Kind, key, err)
			}
		}
		if len(seen) != len(component.SettingsSchema.Properties) {
			return value, fmt.Errorf("incomplete property order in %s", component.Kind)
		}
		for _, key := range component.SettingsSchema.Required {
			if !seen[key] {
				return value, fmt.Errorf("unknown required field %s.%s", component.Kind, key)
			}
		}
		if component.VersionField != "" && !seen[component.VersionField] {
			return value, fmt.Errorf("unknown version field in %s", component.Kind)
		}
		if component.VariantField != "" && !seen[component.VariantField] {
			return value, fmt.Errorf("unknown variant field in %s", component.Kind)
		}
		releases := map[string]bool{}
		for _, release := range component.Versions {
			if component.VersionField == "" || releases[release.Variant+":"+release.Version] || len(release.KubernetesMinors) == 0 {
				return value, fmt.Errorf("invalid version metadata in %s", component.Kind)
			}
			releases[release.Variant+":"+release.Version] = true
			if !slices.Contains(component.SettingsSchema.Properties[component.VersionField].Enum, release.Version) {
				return value, fmt.Errorf("version missing from settings in %s", component.Kind)
			}
			if component.VariantField != "" && !slices.Contains(component.SettingsSchema.Properties[component.VariantField].Enum, release.Variant) {
				return value, fmt.Errorf("version variant missing from settings in %s", component.Kind)
			}
		}
	}
	for _, component := range value.Components {
		for _, kind := range component.Requires {
			if _, exists := byKind[kind]; !exists {
				return value, fmt.Errorf("unknown dependency %s", kind)
			}
		}
	}
	for _, rule := range value.CompatibilityRules {
		component, exists := byKind[rule.Component]
		if !exists {
			return value, fmt.Errorf("unknown rule component")
		}
		target, targetExists := component.SettingsSchema.Properties[rule.Field]
		condition, conditionExists := component.SettingsSchema.Properties[rule.WhenField]
		if !targetExists || !conditionExists || !slices.Contains(condition.Enum, rule.WhenValue) {
			return value, fmt.Errorf("invalid rule field or condition")
		}
		for _, allowed := range rule.AllowedValues {
			if !slices.Contains(target.Enum, allowed) {
				return value, fmt.Errorf("unknown allowed value in rule")
			}
		}
	}
	return value, nil
}

func Default(field api.SettingSchema) string {
	if field.Type == api.Integer {
		number, err := field.Default.AsSettingSchemaDefault1()
		if err == nil {
			return strconv.Itoa(number)
		}
	} else {
		text, err := field.Default.AsSettingSchemaDefault0()
		if err == nil {
			return text
		}
	}
	return ""
}

func DefaultProperty(kind api.NodeType, key string) string {
	for _, component := range current.Components {
		if component.Kind == kind {
			return Default(component.SettingsSchema.Properties[key])
		}
	}
	return ""
}

func property(node api.Node, component api.CatalogComponent, key string) string {
	if value, exists := node.Properties[key]; exists {
		return value
	}
	if key == "hostname" {
		return node.Name
	}
	if (key == "ip" || key == "vip") && node.IP != "" {
		return node.IP
	}
	return Default(component.SettingsSchema.Properties[key])
}

func validateField(field api.SettingSchema, value string) string {
	if field.Type == api.Integer {
		number, err := strconv.ParseFloat(value, 64)
		if !decimal.MatchString(value) || err != nil || math.IsNaN(number) || math.IsInf(number, 0) || math.Trunc(number) != number {
			return "Enter an integer."
		}
		if field.Minimum != nil && number < *field.Minimum {
			return fmt.Sprintf("Minimum value is %g.", *field.Minimum)
		}
		if field.Maximum != nil && number > *field.Maximum {
			return fmt.Sprintf("Maximum value is %g.", *field.Maximum)
		}
	} else {
		if field.MinLength != nil && utf8.RuneCountInString(value) < *field.MinLength {
			return "Value is too short."
		}
		if field.MaxLength != nil && utf8.RuneCountInString(value) > *field.MaxLength {
			return "Value is too long."
		}
		if len(field.Enum) > 0 && !slices.Contains(field.Enum, value) {
			return "This value is not in the server catalog."
		}
		switch field.Format {
		case api.Ipv4:
			address, err := netip.ParseAddr(value)
			if err != nil || !address.Is4() {
				return "Enter a valid IPv4 address."
			}
		case api.Cidr:
			prefix, err := netip.ParsePrefix(value)
			if err != nil || !prefix.Addr().Is4() || strconv.Itoa(prefix.Bits()) != strings.Split(value, "/")[1] {
				return "Enter a valid IPv4 network CIDR."
			}
		case api.Hostname:
			if len(value) > 253 || !hostname.MatchString(value) {
				return "Enter a valid hostname."
			}
		}
	}
	return ""
}

// Validate checks catalog settings and compatibility. Unknown legacy keys remain intact;
// omitted known settings use catalog defaults, while explicit empty values do not.
func Validate(topology *api.Topology) []api.FieldError {
	errors := []api.FieldError{}
	kinds := map[api.NodeType]bool{}
	clusterVersions := []string{}
	for _, node := range topology.Nodes {
		kinds[node.Type] = true
		if node.Type == api.NodeTypeControlPlane {
			version := node.Properties["k8sVersion"]
			if version == "" {
				version = DefaultProperty(api.NodeTypeControlPlane, "k8sVersion")
			}
			clusterVersions = append(clusterVersions, strings.TrimPrefix(version, "v"))
		}
	}
	for index, node := range topology.Nodes {
		path := fmt.Sprintf("nodes[%d].properties", index)
		var component *api.CatalogComponent
		for i := range current.Components {
			if current.Components[i].Kind == node.Type {
				component = &current.Components[i]
				break
			}
		}
		add := func(key, message string) {
			errors = append(errors, api.FieldError{Field: path + "." + key, Message: message})
		}
		if component == nil {
			add("type", "Component is not in the server catalog.")
			continue
		}
		for _, key := range component.PropertyOrder {
			value := property(node, *component, key)
			if key == component.VersionField {
				value = strings.TrimPrefix(value, "v")
			}
			if value == "" && slices.Contains(component.SettingsSchema.Required, key) {
				add(key, "This setting is required.")
				continue
			}
			if message := validateField(component.SettingsSchema.Properties[key], value); message != "" {
				add(key, message)
			}
		}
		if !component.SettingsSchema.AdditionalProperties {
			for key := range node.Properties {
				if _, exists := component.SettingsSchema.Properties[key]; !exists {
					add(key, "Unknown setting.")
				}
			}
		}
		for _, rule := range current.CompatibilityRules {
			if rule.Component == node.Type && property(node, *component, rule.WhenField) == rule.WhenValue &&
				!slices.Contains(rule.AllowedValues, property(node, *component, rule.Field)) {
				add(rule.Field, rule.Message)
			}
		}
		for _, dependency := range component.Requires {
			if !kinds[dependency] {
				add("component", "Requires component: "+string(dependency)+".")
			}
		}
		if component.VersionField != "" {
			version := strings.TrimPrefix(property(node, *component, component.VersionField), "v")
			variant := ""
			if component.VariantField != "" {
				variant = property(node, *component, component.VariantField)
			}
			found := false
			for _, release := range component.Versions {
				if release.Version != version || release.Variant != variant {
					continue
				}
				found = true
				for _, cluster := range clusterVersions {
					parts := strings.Split(cluster, ".")
					minor := cluster
					if len(parts) >= 2 {
						minor = strings.Join(parts[:2], ".")
					}
					if !slices.Contains(release.KubernetesMinors, minor) {
						add(component.VersionField, "Version is incompatible with Kubernetes "+cluster+".")
						break
					}
				}
			}
			if !found {
				add(component.VersionField, "No catalog release matches this version and provider.")
			}
			if node.Type == api.NodeTypeControlPlane {
				for _, cluster := range clusterVersions {
					if cluster != version {
						add(component.VersionField, "Control planes must use the same Kubernetes version.")
						break
					}
				}
			}
		}
	}
	return errors
}
