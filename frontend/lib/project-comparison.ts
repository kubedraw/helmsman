import type { BackendTopology, ProjectRevision } from "./api"
import type { CatalogByKind } from "./catalog"
import type { WorkspaceSnapshot } from "./project-workspace"
import { restoreProjectGraph, serializeProjectGraph } from "./project-graph.ts"

export interface FieldChange { field: string; before?: string; after?: string }
export interface ElementChange {
  id: string
  label: string
  kind: "added" | "removed" | "modified"
  fields: FieldChange[]
}
export interface ProjectContent {
  name: string
  description: string
  status: string
  topology?: BackendTopology | null
}
type Values = Record<string, string | undefined>
const numberOrder = (a: string, b: string) => a < b ? -1 : a > b ? 1 : 0
const point = (value?: {x:number;y:number}) => value ? value.x + ", " + value.y : undefined

function fields(before: Values, after: Values): FieldChange[] {
  return [...new Set([...Object.keys(before), ...Object.keys(after)])].sort(numberOrder)
    .filter(key => before[key] !== after[key])
    .map(field => ({field, before:before[field], after:after[field]}))
}
function mapFields(prefix: string, value?: Record<string,string>): Values {
  return Object.fromEntries(Object.entries(value ?? {}).map(([key,item]) => [prefix + key,item]))
}
function changes<T extends {id:string}>(before: T[], after: T[], values:(item:T)=>Values, label:(item:T)=>string): ElementChange[] {
  const old = new Map(before.map(item => [item.id,item])), next = new Map(after.map(item => [item.id,item]))
  if (old.size !== before.length || next.size !== after.length) throw new Error("Duplicate graph IDs cannot be compared.")
  const result: ElementChange[] = []
  for (const id of [...new Set([...old.keys(),...next.keys()])].sort(numberOrder)) {
    const first=old.get(id), second=next.get(id)
    if (!first || !second) {
      result.push({id,label:label((second ?? first)!),kind:first?"removed":"added",fields:fields(first?values(first):{},second?values(second):{})})
    } else {
      const changed=fields(values(first),values(second))
      if (changed.length) result.push({id,label:label(second),kind:"modified",fields:changed})
    }
  }
  return result
}

export function compareProjectContent(before:ProjectContent, after:ProjectContent, includeLayout=false) {
  const first=before.topology ?? {nodes:[],edges:[]}, second=after.topology ?? {nodes:[],edges:[]}
  const nodeValues=(node:BackendTopology["nodes"][number]):Values=>({
    Type:node.type, Name:node.name, IP:node.ip || undefined, "Display name":node.label,
    ...mapFields("Setting: ",node.properties), ...mapFields("Label: ",node.labels),
    ...(includeLayout ? {Position:point(node.position)} : {}),
  })
  const edgeValues=(edge:BackendTopology["edges"][number]):Values=>({
    Source:edge.source, Target:edge.target, "Source connector":edge.source_handle, "Target connector":edge.target_handle,
  })
  const metadata=fields({Name:before.name,Description:before.description,Status:before.status},
    {Name:after.name,Description:after.description,Status:after.status})
  const nodes=changes(first.nodes,second.nodes,nodeValues,node=>node.label || node.name || node.id)
  const edges=changes(first.edges,second.edges,edgeValues,edge=>edge.source+" → "+edge.target)
  const layout=includeLayout ? fields({
    "Camera position":point(first.viewport), "Camera zoom":first.viewport ? String(first.viewport.zoom):undefined,
  },{
    "Camera position":point(second.viewport), "Camera zoom":second.viewport ? String(second.viewport.zoom):undefined,
  }) : []
  return {metadata,nodes,edges,layout,empty:metadata.length+nodes.length+edges.length+layout.length===0}
}

export function compareRevisionWithDraft(revision:ProjectRevision, state:WorkspaceSnapshot, catalog:CatalogByKind, viewport?:BackendTopology["viewport"], includeLayout=false) {
  if (!state.project || state.project.id !== revision.project_id) throw new Error("The revision belongs to another project.")
  const graph=restoreProjectGraph(revision.topology,catalog)
  return compareProjectContent(
    {...revision,topology:serializeProjectGraph(graph.nodes,graph.edges,graph.viewport)},
    {name:state.name,description:state.description,status:state.project.status,topology:serializeProjectGraph(state.nodes,state.edges,viewport)},
    includeLayout,
  )
}
