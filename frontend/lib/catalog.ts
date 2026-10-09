import type { components } from "./api.generated"
import { Server, Cpu, Database, Network, HardDrive, Boxes, Shield, Globe, Workflow, Container, Radio, GaugeCircle, type LucideIcon } from "lucide-react"

export type NodeKind = components["schemas"]["NodeType"]
export type Catalog = components["schemas"]["Catalog"]
export type CatalogComponent = components["schemas"]["CatalogComponent"]
export type SettingSchema = components["schemas"]["SettingSchema"]
export type NodeCategory = CatalogComponent["category"]
export interface ConfigField extends SettingSchema {
  key: string
  label: string
  inputType: "text" | "number" | "select"
}
export interface ComponentSpec extends CatalogComponent {
  icon: LucideIcon
  accent: "primary" | "success" | "warning" | "info" | "destructive"
  fields: ConfigField[]
}
export type CatalogByKind = Record<NodeKind, ComponentSpec>

// Only presentation belongs to the client. Definitions, defaults and choices come from the API.
const PRESENTATION: Record<NodeKind, Pick<ComponentSpec, "icon" | "accent">> = {
  "control-plane": { icon: Cpu, accent: "primary" },
  worker: { icon: Server, accent: "info" },
  etcd: { icon: Database, accent: "warning" },
  "load-balancer": { icon: Network, accent: "info" },
  cni: { icon: Workflow, accent: "primary" },
  ingress: { icon: Globe, accent: "success" },
  storage: { icon: HardDrive, accent: "warning" },
  registry: { icon: Container, accent: "info" },
  dns: { icon: Radio, accent: "primary" },
  monitoring: { icon: GaugeCircle, accent: "success" },
}
export const CATEGORY_LABELS: Record<NodeCategory, string> = { compute: "Compute", networking: "Networking", storage: "Storage", platform: "Platform" }

export function prepareCatalog(catalog: Catalog): { catalog: Catalog; components: ComponentSpec[]; byKind: CatalogByKind } {
  if (!catalog || typeof catalog.revision !== "string" || !Array.isArray(catalog.components) ||
      !Array.isArray(catalog.compatibility_rules)) throw new Error("The server catalog is invalid.")
  const kinds = new Set<string>()
  const specs = catalog.components.map((component) => {
    const schema = component.settings_schema
    if (!Object.hasOwn(PRESENTATION, component.kind) || kinds.has(component.kind) ||
        !schema || schema.type !== "object" || !schema.properties || !Array.isArray(schema.required) ||
        !Array.isArray(component.property_order) || !Array.isArray(component.versions) || !Array.isArray(component.requires)) {
      throw new Error("The server catalog is invalid.")
    }
    kinds.add(component.kind)
    const fields = component.property_order.map((key) => {
      const field = schema.properties[key]
      if (!field || (field.type !== "string" && field.type !== "integer") ||
          typeof field.default !== (field.type === "integer" ? "number" : "string") ||
          (field.enum !== undefined && (!Array.isArray(field.enum) || field.enum.some((item) => typeof item !== "string")))) {
        throw new Error("The server catalog has an invalid settings schema.")
      }
      return { ...field, key, label: field.title, inputType: field.enum ? "select" as const : field.type === "integer" ? "number" as const : "text" as const }
    })
    if (new Set(component.property_order).size !== fields.length || fields.length !== Object.keys(schema.properties).length ||
        schema.required.some((key) => !Object.hasOwn(schema.properties, key))) throw new Error("The server catalog has an invalid property order.")
    return { ...component, ...PRESENTATION[component.kind], fields }
  })
  if (Object.keys(PRESENTATION).some((kind) => !kinds.has(kind))) throw new Error("The server catalog is missing a supported component.")
  const byKind = Object.fromEntries(specs.map((spec) => [spec.kind, spec])) as CatalogByKind
  for (const spec of specs) {
    if (spec.requires.some((kind) => !byKind[kind]) ||
        (spec.version_field && !spec.settings_schema.properties[spec.version_field]) ||
        (spec.variant_field && !spec.settings_schema.properties[spec.variant_field])) throw new Error("The server catalog has invalid references.")
  }
  for (const rule of catalog.compatibility_rules) {
    const spec = byKind[rule.component]
    if (!spec?.settings_schema.properties[rule.field] || !spec.settings_schema.properties[rule.when_field] ||
        !Array.isArray(rule.allowed_values) || rule.allowed_values.length === 0) throw new Error("The server catalog has an invalid compatibility rule.")
  }
  return { catalog, components: specs, byKind }
}

export const ACCENT_VAR: Record<ComponentSpec["accent"], string> = {
  primary: "var(--primary)", success: "var(--success)", warning: "var(--warning)", info: "var(--info)", destructive: "var(--destructive)",
}
export function withAlpha(color: string, percent: number): string {
  return "color-mix(in oklch, " + color + " " + percent + "%, transparent)"
}
export const PLATFORM_ICONS = { Boxes, Shield }
