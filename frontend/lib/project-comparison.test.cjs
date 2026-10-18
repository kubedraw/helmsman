const {test}=require("node:test")
const assert=require("node:assert/strict")
const {compareProjectContent,compareRevisionWithDraft}=require("./project-comparison.ts")
const {restoreProjectGraph}=require("./project-graph.ts")
const {prepareCatalog}=require("./catalog.ts")
const {byKind}=prepareCatalog(require("../../backend/shared/catalog/catalog.json"))
const node=(id,extra={})=>({id,type:"worker",name:id,properties:{cpu:"4"},...extra})
const content=(nodes=[],edges=[],extra={})=>({name:"Cluster",description:"",status:"draft",topology:{nodes,edges},...extra})
const immutable=value=>{if(value&&typeof value==="object"){Object.values(value).forEach(immutable);Object.freeze(value)}return value}

test("comparison detects added, removed and modified nodes, settings and links without mutating snapshots",()=>{
 const first=immutable(content([node("worker",{properties:{cpu:"4",custom:""},labels:{zone:"a"}}),node("removed")],
  [{id:"link",source:"removed",target:"worker",source_handle:"out"}]))
 const second=immutable(content([node("worker",{type:"control-plane",properties:{cpu:"8",fresh:""},labels:{zone:"b"}}),node("added")],
  [{id:"link",source:"added",target:"worker",source_handle:"next"},{id:"new",source:"worker",target:"added"}],
  {name:"Changed",description:"New description",status:"planned"}))
 const result=compareProjectContent(first,second)
 assert.equal(result.empty,false)
 assert.deepEqual(result.metadata.map(item=>item.field),["Description","Name","Status"])
 assert.deepEqual(result.nodes.map(item=>[item.id,item.kind]),[["added","added"],["removed","removed"],["worker","modified"]])
 const fields=new Map(result.nodes[2].fields.map(item=>[item.field,item]))
 assert.deepEqual(fields.get("Setting: cpu"),{field:"Setting: cpu",before:"4",after:"8"})
 assert.deepEqual(fields.get("Setting: custom"),{field:"Setting: custom",before:"",after:undefined})
 assert.deepEqual(fields.get("Setting: fresh"),{field:"Setting: fresh",before:undefined,after:""})
 assert.equal(fields.get("Type").after,"control-plane")
 assert.equal(fields.get("Label: zone").after,"b")
 assert.deepEqual(result.edges.map(item=>[item.id,item.kind]),[["link","modified"],["new","added"]])
 assert.deepEqual(result.edges[0].fields.map(item=>item.field),["Source","Source connector"])
 assert.equal(first.topology.nodes[0].properties.cpu,"4")
})

test("array order, property order, empty maps and absent topology do not produce changes",()=>{
 const one=content([node("a",{properties:{cpu:"4",x:"a"},labels:{a:"a",b:"b"}}),node("b")],
 [{id:"x",source:"a",target:"b"},{id:"y",source:"b",target:"a"}])
 const two=content([node("b",{labels:{}}),node("a",{properties:{x:"a",cpu:"4"},labels:{b:"b",a:"a"}})],
 [...one.topology.edges].reverse())
 assert.equal(compareProjectContent(one,two).empty,true)
 assert.equal(compareProjectContent(content([],[],{topology:null}),content()).empty,true)
})

test("layout and camera are opt-in; connector changes remain semantic changes",()=>{
 const one=content([node("a",{position:{x:0,y:0}})])
 one.topology.viewport={x:0,y:0,zoom:1}
 const two=structuredClone(one)
 two.topology.nodes[0].position={x:40,y:80}
 two.topology.viewport={x:10,y:20,zoom:2}
 assert.equal(compareProjectContent(one,two).empty,true)
 const diff=compareProjectContent(one,two,true)
 assert.equal(diff.nodes[0].fields[0].field,"Position")
 assert.deepEqual(diff.layout.map(item=>item.field),["Camera position","Camera zoom"])
 const removed=compareProjectContent(content([node("a"),node("b")],[{id:"old",source:"a",target:"b"}]),content([node("a"),node("b")]))
 assert.equal(removed.edges[0].kind,"removed")
})

test("legacy snapshots compare against the same catalogue defaults used when opening the graph",()=>{
 const revision={project_id:"project",revision:1,name:"Legacy",description:"",status:"draft",
 topology:{nodes:[node("old",{properties:undefined})],edges:[]}}
 const graph=restoreProjectGraph(revision.topology,byKind)
 const state={...graph,name:"Legacy",description:"",project:{id:"project",status:"draft",revision:1}}
 assert.equal(compareRevisionWithDraft(revision,state,byKind).empty,true)
 const runtime={...state,nodes:state.nodes.map(node=>({...node,selected:true,measured:{width:100},data:{...node.data,status:"ready"}}))}
 assert.equal(compareRevisionWithDraft(revision,runtime,byKind).empty,true)
 state.name="Unsaved name"
 state.nodes[0].data.config.cpu=8
 const diff=compareRevisionWithDraft(revision,state,byKind)
 assert.deepEqual(diff.metadata,[{field:"Name",before:"Legacy",after:"Unsaved name"}])
 assert.ok(diff.nodes[0].fields.some(item=>item.field==="Setting: cpu"&&item.after==="8"))
 assert.equal(revision.name,"Legacy")
})

test("foreign, duplicate or malformed snapshots cannot produce a misleading comparison",()=>{
 const revision={project_id:"one",name:"Name",description:"",status:"draft",topology:{nodes:[],edges:[]}}
 const state={project:{id:"two",revision:2,status:"draft"},name:"Name",description:"",nodes:[],edges:[]}
 assert.throws(()=>compareRevisionWithDraft(revision,state,byKind),/another project/)
 assert.throws(()=>compareRevisionWithDraft(revision,{...state,project:null},byKind),/another project/)
 state.project.id="one"
 revision.topology={nodes:[node("same"),node("same")],edges:[]}
 assert.throws(()=>compareRevisionWithDraft(revision,state,byKind),/invalid/)
 assert.throws(()=>compareProjectContent(content([node("same"),node("same")]),content()),/Duplicate/)
})
