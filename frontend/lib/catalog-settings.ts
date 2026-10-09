import type { Catalog, CatalogComponent, SettingSchema } from "./catalog"
import type { BackendTopology, BackendNode } from "./api"

export const normalizeVersion = (version: string) => version.replace(/^v/, "")
export const versionMinor = (version: string) => normalizeVersion(version).split(".").slice(0, 2).join(".")
type Config = Record<string, string | number>

export function defaultConfig(component: CatalogComponent): Config {
  return Object.fromEntries(Object.entries(component.settings_schema.properties).map(([key, field]) => [key, field.default]))
}
function value(node: BackendNode, component: CatalogComponent, key: string) {
  if (node.properties && Object.hasOwn(node.properties, key)) return node.properties[key]
  if (key === "hostname") return node.name
  if ((key === "ip" || key === "vip") && node.ip) return node.ip
  return String(component.settings_schema.properties[key]?.default ?? "")
}
export function clusterVersions(catalog: Catalog, topology: BackendTopology): string[] {
  const cp = catalog.components.find((component) => component.kind === "control-plane")
  if (!cp) return []
  return topology.nodes.filter((node) => node.type === "control-plane").map((node) =>
    normalizeVersion(node.properties?.k8sVersion || String(cp.settings_schema.properties.k8sVersion.default)))
}
const ipv4 = (text: string) => {
  const parts = text.split(".")
  return parts.length === 4 && parts.every((part) => /^(0|[1-9][0-9]{0,2})$/.test(part) && Number(part) <= 255)
}
export function settingError(field: SettingSchema, text: string): string | null {
  if (field.type === "integer") {
    const number = Number(text)
    if (!/^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$/.test(text) || !Number.isFinite(number) || !Number.isInteger(number)) return "Enter an integer."
    if (field.minimum !== undefined && number < field.minimum) return "Minimum value is " + field.minimum + "."
    if (field.maximum !== undefined && number > field.maximum) return "Maximum value is " + field.maximum + "."
  } else {
    if (field.minLength !== undefined && Array.from(text).length < field.minLength) return "Value is too short."
    if (field.maxLength !== undefined && Array.from(text).length > field.maxLength) return "Value is too long."
    if (field.enum && !field.enum.includes(text)) return "This value is not in the server catalog."
    if (field.format === "ipv4" && !ipv4(text)) return "Enter a valid IPv4 address."
    if (field.format === "cidr") {
      const [address, prefix, extra] = text.split("/")
      if (extra !== undefined || !ipv4(address) || !/^(0|[1-9][0-9]?)$/.test(prefix ?? "") || Number(prefix) > 32) return "Enter a valid IPv4 network CIDR."
    }
    if (field.format === "hostname" && (text.length > 253 || !/^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$/.test(text))) return "Enter a valid hostname."
  }
  return null
}

export function validateCatalog(catalog: Catalog, topology: BackendTopology) {
  const errors: { field: string; message: string }[] = []
  const kinds = new Set(topology.nodes.map((node) => node.type))
  const clusters = clusterVersions(catalog, topology)
  topology.nodes.forEach((node, index) => {
    const component = catalog.components.find((item) => item.kind === node.type)
    const add = (key: string, message: string) => errors.push({ field: "nodes[" + index + "].properties." + key, message })
    if (!component) { add("type", "Component is not in the server catalog."); return }
    for (const key of component.property_order) {
      let text = value(node, component, key)
      if (key === component.version_field) text = normalizeVersion(text)
      if (text === "" && component.settings_schema.required.includes(key)) { add(key, "This setting is required."); continue }
      const error = settingError(component.settings_schema.properties[key], text)
      if (error) add(key, error)
    }
    if (!component.settings_schema.additionalProperties) {
      for (const key of Object.keys(node.properties ?? {})) {
        if (!Object.hasOwn(component.settings_schema.properties, key)) add(key, "Unknown setting.")
      }
    }
    for (const rule of catalog.compatibility_rules) {
      if (rule.component === node.type && value(node, component, rule.when_field) === rule.when_value &&
          !rule.allowed_values.includes(value(node, component, rule.field))) add(rule.field, rule.message)
    }
    for (const dependency of component.requires) if (!kinds.has(dependency)) add("component", "Requires component: " + dependency + ".")
    if (component.version_field) {
      const selected = normalizeVersion(value(node, component, component.version_field))
      const variant = component.variant_field ? value(node, component, component.variant_field) : ""
      const release = component.versions.find((entry) => entry.version === selected && (entry.variant ?? "") === variant)
      if (!release) add(component.version_field, "No catalog release matches this version and provider.")
      else {
        const incompatible = clusters.find((cluster) => !release.kubernetes_minors.includes(versionMinor(cluster)))
        if (incompatible) add(component.version_field, "Version is incompatible with Kubernetes " + incompatible + ".")
      }
      if (node.type === "control-plane" && clusters.some((cluster) => cluster !== selected)) add(component.version_field, "Control planes must use the same Kubernetes version.")
    }
  })
  return errors
}

export function fieldOptions(catalog: Catalog, component: CatalogComponent, key: string, config: Config, clusters: string[] = []) {
  let options = component.settings_schema.properties[key].enum ?? []
  for (const rule of catalog.compatibility_rules) {
    if (rule.component === component.kind && rule.field === key && String(config[rule.when_field] ?? component.settings_schema.properties[rule.when_field].default) === rule.when_value) {
      options = options.filter((option) => rule.allowed_values.includes(option))
    }
  }
  const compatible = (release: CatalogComponent["versions"][number]) =>
    component.kind === "control-plane" || clusters.every((cluster) => release.kubernetes_minors.includes(versionMinor(cluster)))
  if (key === component.version_field) {
    const variant = component.variant_field ? String(config[component.variant_field] ?? component.settings_schema.properties[component.variant_field].default) : ""
    options = options.filter((option) => component.versions.some((release) =>
      release.version === normalizeVersion(option) && (release.variant ?? "") === variant && compatible(release)))
  }
  if (key === component.variant_field && component.version_field) {
    options = options.filter((option) => component.versions.some((release) => release.variant === option && compatible(release)))
  }
  return options
}

// Adjust dependent choices only after an explicit controlling-field edit.
export function reconcileConfig(catalog: Catalog, component: CatalogComponent, config: Config, key: string, selected: string | number, clusters: string[] = []): Config {
  const next = { ...config, [key]: selected }
  const dependents = new Set(catalog.compatibility_rules.filter((rule) => rule.component === component.kind && rule.when_field === key).map((rule) => rule.field))
  if (component.variant_field === key && component.version_field) dependents.add(component.version_field)
  for (const dependent of dependents) {
    const choices = fieldOptions(catalog, component, dependent, next, clusters)
    if (choices.length && !choices.includes(String(next[dependent] ?? component.settings_schema.properties[dependent].default))) next[dependent] = choices[0]
  }
  return next
}
