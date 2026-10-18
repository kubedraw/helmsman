const { test } = require("node:test")
const assert = require("node:assert/strict")
const { prepareCatalog } = require("./catalog.ts")
const fixture = require("../../backend/shared/catalog/catalog.json")
const { components: COMPONENT_CATALOG, byKind: catalog } = prepareCatalog(fixture)
const { serializeProjectGraph, restoreProjectGraph: restoreGraph, projectFingerprint } = require("./project-graph.ts")
const { ProjectWorkspace: Workspace } = require("./project-workspace.ts")
const restoreProjectGraph = (topology) => restoreGraph(topology, catalog)
class ProjectWorkspace extends Workspace {
  constructor(user, role, graph, dependencies) { super(user, role, graph, { ...dependencies, catalog }) }
}
const { ApiError } = require("./http.ts")

const user = "2b0abc58-1df2-4f5e-9f11-9a529ef2c023"
const id = "28d7b9dc-e2a0-4f83-9cdb-16b34d75aabb"
const key = "helmsman:active-project:" + user
function initial() {
  const spec = COMPONENT_CATALOG.find((item) => item.kind === "worker")
  return {
    nodes: [{
      id: "n6", type: "k8s", position: { x: -123.5, y: 456.25 },
      data: { kind: "worker", label: "Display name", status: "idle",
        config: { ...Object.fromEntries(spec.fields.map((field) => [field.key, field.default])), custom: "preserved" },
        labels: { pool: "production" } },
    }, { id: "cp", type: "k8s", position: { x: 0, y: 0 }, data: {
      kind: "control-plane", label: "Control Plane", status: "idle",
      config: Object.fromEntries(COMPONENT_CATALOG.find((item) => item.kind === "control-plane").fields.map((field) => [field.key, field.default])),
    } }],
    edges: [{ id: "link", source: "cp", target: "n6", sourceHandle: "out", targetHandle: "in" }],
  }
}
function project(graph = serializeProjectGraph(initial().nodes, initial().edges)) {
  return { id, revision: 1, name: "Saved", description: "Description", user_id: user, topology: graph,
    status: "draft", created_at: "2026-10-09T10:00:00Z", updated_at: "2026-10-09T10:00:00Z" }
}
function storage() {
  const values = new Map()
  return { values, getItem: (name) => values.get(name) ?? null,
    setItem: (name, value) => values.set(name, value), removeItem: (name) => values.delete(name) }
}
function fakeAPI(overrides = {}) {
  return {
    get: async () => project(), list: async () => [project()],
    create: async (body) => ({ ...project(body.topology), name: body.name, description: body.description }),
    update: async (_id, body) => ({ ...project(body.topology), name: body.name, description: body.description }),
    delete: async () => undefined, ...overrides,
  }
}
function deferred() {
  let resolve
  let reject
  const promise = new Promise((yes, no) => { resolve = yes; reject = no })
  return { promise, resolve, reject }
}

test("project graphs round-trip node IDs, display labels, numeric settings, positions, handles and viewport", () => {
  const { nodes, edges } = initial()
  const viewport = { x: 135.5, y: -68.25, zoom: 1.75 }
  const stored = serializeProjectGraph(nodes, edges, viewport)
  assert.equal(stored.nodes[0].name, "worker-01")
  assert.equal(stored.nodes[0].label, "Display name")
  assert.equal(stored.nodes[0].properties.cpu, "4")
  const restored = restoreProjectGraph(JSON.parse(JSON.stringify(stored)))
  assert.deepEqual(restored.nodes.map((node) => node.id), nodes.map((node) => node.id))
  assert.deepEqual(restored.nodes[0].position, nodes[0].position)
  assert.equal(restored.nodes[0].data.config.cpu, 4)
  assert.equal(restored.nodes[0].data.config.custom, "preserved")
  assert.deepEqual(restored.nodes[0].data.labels, { pool: "production" })
  assert.equal(restored.edges[0].sourceHandle, "out")
  assert.deepEqual(restored.viewport, viewport)
  assert.deepEqual(serializeProjectGraph(restored.nodes, restored.edges, restored.viewport), stored)
})

test("legacy graphs get deterministic positions/defaults; null topology opens an empty graph", () => {
  const legacy = { nodes: [{ id: "old", type: "worker", name: "legacy-host", ip: "10.1.0.1" }], edges: [] }
  const first = restoreProjectGraph(legacy)
  assert.deepEqual(first, restoreProjectGraph(legacy))
  assert.equal(first.nodes[0].data.config.hostname, "legacy-host")
  assert.equal(first.nodes[0].data.config.ip, "10.1.0.1")
  assert.equal(first.nodes[0].data.status, "idle")
  assert.deepEqual(restoreProjectGraph(null), { nodes: [], edges: [] })
})

test("invalid or ambiguous saved graphs are rejected before replacing the current workspace", async () => {
  for (const topology of [
    {}, { nodes: null, edges: [] },
    { nodes: [{ id: "x", type: { toString: () => "worker" }, name: "x" }], edges: [] },
    { nodes: [{ id: "x", type: "worker", name: "x", labels: { pool: 123 } }], edges: [] },
    { nodes: [{ id: "x", type: "worker", name: "x", labels: ["wrong"] }], edges: [] },
    { nodes: [{ id: "x", type: "unsupported", name: "x" }], edges: [] },
    { nodes: [{ id: "x", type: "worker", name: "x", position: { x: NaN, y: 0 } }], edges: [] },
    { nodes: [{ id: "x", type: "worker", name: "x" }, { id: "x", type: "worker", name: "duplicate" }], edges: [] },
    { nodes: [{ id: "x", type: "worker", name: "x" }], edges: [{ id: "e", source: "x", target: "missing" }] },
  ]) {
    assert.throws(() => restoreProjectGraph(topology), /invalid/)
    const workspace = new ProjectWorkspace(user, "editor", initial(), { api: fakeAPI({ get: async () => project(topology) }), storage: storage() })
    const before = workspace.getSnapshot().nodes
    assert.equal(await workspace.openProject(id), false)
    assert.equal(workspace.getSnapshot().nodes, before)
    assert.equal(workspace.getSnapshot().project, null)
  }
})

test("dirty tracking ignores selection, measurement and execution state but includes graph and metadata edits", () => {
  const { nodes, edges } = initial()
  const original = projectFingerprint("Name", "", nodes, edges)
  const runtime = nodes.map((node) => ({ ...node, selected: true, width: 224, measured: { width: 224, height: 110 }, data: { ...node.data, status: "ready" } }))
  assert.equal(projectFingerprint("Name", "", runtime, edges.map((edge) => ({ ...edge, selected: true, className: "edge-animated" }))), original)
  assert.notEqual(projectFingerprint("Changed", "", nodes, edges), original)
  assert.notEqual(projectFingerprint("Name", "description", nodes, edges), original)
  assert.notEqual(projectFingerprint("Name", "", nodes.map((node) => ({ ...node, position: { x: 999, y: 1 } })), edges), original)
})

test("UI project lifecycle creates, updates, opens, lists and deletes through the API", async () => {
  const savedSelection = storage()
  const calls = []
  const api = fakeAPI({
    create: async (body) => { calls.push(["create", body]); return { ...project(body.topology), name: body.name, description: body.description } },
    update: async (projectId, body) => { calls.push(["update", projectId, body]); return { ...project(body.topology), name: body.name, description: body.description } },
    delete: async (projectId) => { calls.push(["delete", projectId]) },
  })
  const workspace = new ProjectWorkspace(user, "editor", initial(), { api, storage: savedSelection })
  workspace.setName("  My project  ")
  workspace.setDescription("My description")
  workspace.setViewport({ x: 20, y: 30, zoom: 0.8 })
  assert.equal(workspace.isDirty(), true)
  assert.equal(await workspace.save(), true)
  assert.equal(calls[0][0], "create")
  assert.equal(calls[0][1].name, "My project")
  assert.deepEqual(calls[0][1].topology.viewport, { x: 20, y: 30, zoom: 0.8 })
  assert.equal(savedSelection.getItem(key), id)
  assert.equal(workspace.isDirty(), false)
  workspace.setDescription("")
  assert.equal(await workspace.save(), true)
  assert.equal(calls[1][0], "update")
  assert.equal(calls[1][2].description, "")
  assert.equal(calls[1][2].expected_revision, 1)
  assert.equal(await workspace.loadList(), true)
  assert.equal(workspace.getSnapshot().projects.length, 1)
  assert.equal(await workspace.openProject(id), true)
  assert.equal(workspace.getSnapshot().name, "Saved")
  assert.equal(workspace.isDirty(), false)
  assert.equal(await workspace.deleteProject(id), true)
  assert.deepEqual(workspace.getSnapshot().nodes, [])
  assert.equal(workspace.getSnapshot().project, null)
  assert.equal(savedSelection.getItem(key), null)
})

test("refresh restores only the active project belonging to the current user; missing projects clear selection", async () => {
  const savedSelection = storage()
  savedSelection.setItem(key, id)
  const requested = []
  const workspace = new ProjectWorkspace(user, "viewer", initial(), { storage: savedSelection, api: fakeAPI({ get: async (value) => { requested.push(value); return project() } }) })
  assert.equal(await workspace.initialize(), true)
  assert.deepEqual(requested, [id])
  assert.equal(workspace.getSnapshot().project.id, id)
  const other = new ProjectWorkspace("another-user", "viewer", initial(), { storage: savedSelection, api: fakeAPI({ get: async () => { throw new Error("cross-user restore") } }) })
  assert.equal(await other.initialize(), true)
  assert.equal(other.getSnapshot().project, null)
  const missing = new ProjectWorkspace(user, "viewer", initial(), { storage: savedSelection, api: fakeAPI({ get: async () => { throw new ApiError("Project not found", 404, "not_found", "request-id") } }) })
  assert.equal(await missing.initialize(), false)
  assert.equal(savedSelection.getItem(key), null)
})

test("failed saves and deletes preserve unsaved changes, the active project and a useful error", async () => {
  const savedSelection = storage()
  const failure = new ApiError("Service unavailable", 502, "upstream_unavailable", "trace-id")
  const workspace = new ProjectWorkspace(user, "editor", initial(), {
    storage: savedSelection, api: fakeAPI({ update: async () => { throw failure }, delete: async () => { throw failure } }),
  })
  await workspace.openProject(id)
  workspace.setName("Edited")
  const nodes = workspace.getSnapshot().nodes
  assert.equal(await workspace.save(), false)
  assert.equal(workspace.isDirty(), true)
  assert.equal(workspace.getSnapshot().nodes, nodes)
  assert.match(workspace.getSnapshot().error, /trace-id/)
  assert.equal(await workspace.deleteProject(id), false)
  assert.equal(workspace.getSnapshot().project.id, id)
  assert.equal(savedSelection.getItem(key), id)
})

test("an older save response never overwrites edits made while it was in flight; duplicate submissions are blocked", async () => {
  const completion = deferred()
  let submitted
  let count = 0
  const workspace = new ProjectWorkspace(user, "editor", initial(), {
    storage: storage(), api: fakeAPI({ create: async (body) => { submitted = body; count++; return completion.promise } }),
  })
  workspace.setName("First")
  const saving = workspace.save()
  assert.equal(await workspace.save(), false)
  workspace.setName("Second")
  workspace.setNodes((nodes) => nodes.map((node) => ({ ...node, position: { x: 50, y: 60 } })))
  completion.resolve({ ...project(submitted.topology), name: submitted.name })
  assert.equal(await saving, true)
  assert.equal(count, 1)
  assert.equal(workspace.getSnapshot().name, "Second")
  assert.deepEqual(workspace.getSnapshot().nodes[0].position, { x: 50, y: 60 })
  assert.equal(workspace.isDirty(), true)
})

test("late project responses after logout/unmount are ignored and requests are canceled", async () => {
  const completion = deferred()
  let signal
  const workspace = new ProjectWorkspace(user, "editor", initial(), {
    storage: storage(), api: fakeAPI({ get: async (_id, options) => { signal = options.signal; return completion.promise } }),
  })
  const opening = workspace.openProject(id)
  workspace.dispose()
  assert.equal(signal.aborted, true)
  completion.resolve(project())
  assert.equal(await opening, false)
  assert.equal(workspace.getSnapshot().project, null)
})

test("repeat initialization ignores the first canceled restore and accepts only the newest result", async () => {
  const savedSelection = storage()
  savedSelection.setItem(key, id)
  const first = deferred()
  const second = deferred()
  let count = 0
  const workspace = new ProjectWorkspace(user, "editor", initial(), {
    storage: savedSelection, api: fakeAPI({ get: async () => (++count === 1 ? first.promise : second.promise) }),
  })
  const oldRestore = workspace.initialize()
  const newRestore = workspace.initialize()
  second.resolve({ ...project(), name: "Newest" })
  assert.equal(await newRestore, true)
  first.resolve({ ...project(), name: "Old" })
  assert.equal(await oldRestore, false)
  assert.equal(workspace.getSnapshot().name, "Newest")
})

test("viewers cannot submit writes; invalid names are rejected before a request", async () => {
  let writes = 0
  const api = fakeAPI({ create: async () => { writes++; return project() }, delete: async () => { writes++ } })
  const viewer = new ProjectWorkspace(user, "viewer", initial(), { storage: storage(), api })
  assert.equal(await viewer.save(), false)
  assert.equal(await viewer.deleteProject(id), false)
  const editor = new ProjectWorkspace(user, "editor", initial(), { storage: storage(), api })
  editor.setName(" ")
  assert.equal(await editor.save(), false)
  assert.equal(writes, 0)
})

test("unavailable browser storage does not prevent server-side project persistence", async () => {
  const blocked = { getItem: () => { throw new Error("blocked") }, setItem: () => { throw new Error("blocked") }, removeItem: () => { throw new Error("blocked") } }
  const workspace = new ProjectWorkspace(user, "editor", initial(), { storage: blocked, api: fakeAPI() })
  assert.equal(await workspace.initialize(), true)
  assert.equal(await workspace.save(), true)
  assert.equal(workspace.getSnapshot().project.id, id)
})

test("saved templates open as new drafts and never overwrite the active project", async () => {
  const store = storage()
  let creates = 0, updates = 0
  const workspace = new ProjectWorkspace(user, "editor", initial(), { storage: store, api: fakeAPI({
    create: async (body) => { creates++; return { ...project(body.topology), name: body.name, description: body.description } },
    update: async () => { updates++; throw new Error("must create a new project") },
  }) })
  await workspace.openProject(id)
  workspace.loadTemplate({ ...project(), id: "template-id", revision: 2, name: "Reusable",
    topology: serializeProjectGraph(initial().nodes, initial().edges, { x: 10, y: 20, zoom: 2 }) })
  assert.equal(workspace.getSnapshot().project, null)
  assert.equal(workspace.getSnapshot().name, "Reusable")
  assert.equal(workspace.isDirty(), true)
  assert.equal(store.getItem(key), null)
  assert.deepEqual(workspace.getViewport(), { x: 10, y: 20, zoom: 2 })
  assert.equal(await workspace.save(), true)
  assert.equal(creates, 1); assert.equal(updates, 0)
  const before = workspace.getSnapshot()
  assert.throws(() => workspace.loadTemplate({ ...project(), topology: {} }))
  assert.equal(workspace.getSnapshot(), before)
})

test("team grants allow shared drafts without granting personal write access", async () => {
  const teamId = "8b0abc58-1df2-4f5e-9f11-9a529ef2c023"
  const payloads = []
  const workspace = new ProjectWorkspace(user, "viewer", initial(), { storage: storage(), api: fakeAPI({
    create: async (body) => { payloads.push(body); return { ...project(body.topology), team_id: body.team_id, access_role: "editor", revision: 1 } },
  }) })
  assert.equal(workspace.canWrite, false)
  assert.equal(workspace.setTeam({ id: teamId, role: "editor" }), true)
  assert.equal(workspace.canWrite, true)
  assert.equal(workspace.canManagePersonalTemplates, false)
  assert.equal(await workspace.save(), true)
  assert.equal(payloads[0].team_id, teamId)
  assert.equal(workspace.setTeam(null), false)
  workspace.syncTeamRoles([{ id: teamId, role: "viewer" }])
  assert.equal(workspace.canWrite, false)
  assert.equal(await workspace.save(), false)
})
test("a global admin remains read-only in a team where their role is viewer", async () => {
  const workspace = new ProjectWorkspace(user, "admin", initial(), { storage: storage(), api: fakeAPI({
    get: async () => ({ ...project(), team_id: "team", access_role: "viewer" }),
  }) })
  await workspace.openProject(id)
  assert.equal(workspace.canWrite, false)
  assert.equal(await workspace.save(), false)
})


test("two editors preserve the losing draft and save an independent copy in the same team", async () => {
  const teamId = "8b0abc58-1df2-4f5e-9f11-9a529ef2c023"
  let server = { ...project(), team_id: teamId, access_role: "editor" }
  const copyId = "38d7b9dc-e2a0-4f83-9cdb-16b34d75aabb"
  const updates = []
  const copies = []
  const api = fakeAPI({
    get: async () => structuredClone(server),
    update: async (projectId, body) => {
      updates.push(body)
      assert.equal(projectId, id)
      if (body.expected_revision !== server.revision) throw new ApiError("Project changed", 409, "conflict", "conflict-request")
      server = { ...server, name: body.name, description: body.description, topology: body.topology, revision: server.revision + 1 }
      return structuredClone(server)
    },
    create: async (body) => { copies.push(body); return { ...project(body.topology), ...body, id: copyId, access_role: "editor" } },
  })
  const first = new ProjectWorkspace(user, "viewer", initial(), { api, storage: storage() })
  const savedSelection = storage()
  const second = new ProjectWorkspace(user, "viewer", initial(), { api, storage: savedSelection })
  await first.openProject(id); await second.openProject(id)
  first.setName("First editor")
  assert.equal(await first.save(), true)
  second.setName("Second editor")
  second.setNodes(nodes => nodes.map(node => ({ ...node, position: { x: 321, y: 654 } })))
  second.setViewport({ x: 5, y: 6, zoom: 1.25 })
  const before = second.getSnapshot()
  assert.equal(await second.save(), false)
  assert.equal(second.getSnapshot().saveConflict, true)
  assert.equal(second.getSnapshot().project.revision, 1)
  assert.equal(second.getSnapshot().baseline, before.baseline)
  assert.equal(second.getSnapshot().nodes, before.nodes)
  assert.equal(second.getSnapshot().name, "Second editor")
  assert.match(second.getSnapshot().error, /conflict-request/)
  assert.equal(server.name, "First editor")
  assert.equal(server.revision, 2)
  assert.equal(second.isDirty(), true)
  assert.equal(await second.save(), false)
  assert.equal(updates.length, 2, "a conflict must not be retried with a freshly fetched revision")
  assert.equal(await second.saveCopy(), true)
  assert.equal(copies[0].team_id, teamId)
  assert.equal(copies[0].expected_revision, undefined)
  assert.deepEqual(copies[0].topology.viewport, { x: 5, y: 6, zoom: 1.25 })
  assert.deepEqual(copies[0].topology.nodes[0].position, { x: 321, y: 654 })
  assert.equal(second.getSnapshot().project.id, copyId)
  assert.equal(second.getSnapshot().name, "Second editor (copy)")
  assert.equal(second.getSnapshot().saveConflict, false)
  assert.equal(second.isDirty(), false)
  assert.equal(savedSelection.getItem(key), copyId)
  assert.equal(server.name, "First editor")
  assert.equal(server.revision, 2)
})

test("failed conflict recovery preserves local edits; a confirmed open accepts only the loaded revision", async () => {
  let failGet = false
  let failCopy = true
  const remote = { ...project(), name: "Latest server version", revision: 2 }
  const workspace = new ProjectWorkspace(user, "editor", initial(), { storage: storage(), api: fakeAPI({
    get: async () => { if (failGet) throw new Error("Server offline"); return remote },
    update: async () => { throw new ApiError("Changed", 409, "conflict", null) },
    create: async (body) => { if (failCopy) throw new ApiError("Unavailable", 503, "internal_error", "copy-request"); return { ...project(body.topology), ...body } },
  }) })
  await workspace.openProject(id)
  workspace.setName("Local changes")
  await workspace.save()
  const nodes = workspace.getSnapshot().nodes
  assert.equal(await workspace.saveCopy(), false)
  assert.equal(workspace.getSnapshot().saveConflict, true)
  assert.equal(workspace.getSnapshot().name, "Local changes")
  assert.equal(workspace.getSnapshot().nodes, nodes)
  assert.match(workspace.getSnapshot().error, /copy-request/)
  failGet = true
  assert.equal(await workspace.openProject(id), false)
  assert.equal(workspace.getSnapshot().saveConflict, true)
  assert.equal(workspace.isDirty(), true)
  failGet = false
  assert.equal(await workspace.openProject(id), true)
  assert.equal(workspace.getSnapshot().project.revision, 2)
  assert.equal(workspace.getSnapshot().name, remote.name)
  assert.equal(workspace.getSnapshot().saveConflict, false)
  assert.equal(workspace.isDirty(), false)
  // A later failed save can still be recovered after another outage.
  workspace.setDescription("Another local edit"); await workspace.save()
  failCopy = false
  assert.equal(await workspace.saveCopy(), true)
  assert.equal(workspace.getSnapshot().description, "Another local edit")
})

test("copy responses and conflict responses arriving after disposal never replace the editor", async () => {
  for (const action of ["copy", "conflict"]) {
    const completion = deferred()
    const workspace = new ProjectWorkspace(user, "editor", initial(), { storage: storage(), api: fakeAPI({
      update: async () => { if (action === "conflict") return completion.promise; throw new ApiError("Changed", 409, "conflict", null) },
      create: async () => completion.promise,
    }) })
    await workspace.openProject(id)
    workspace.setName("Keep draft")
    if (action === "copy") await workspace.save()
    const pending = action === "copy" ? workspace.saveCopy() : workspace.save()
    workspace.dispose()
    const before = workspace.getSnapshot()
    if (action === "copy") completion.resolve({ ...project(), id: "copy" })
    else completion.reject(new ApiError("Changed", 409, "conflict", null))
    assert.equal(await pending, false)
    assert.equal(workspace.getSnapshot(), before)
  }
})

test("a successful copy keeps edits made during the request dirty", async () => {
  const completion = deferred()
  let body
  const workspace = new ProjectWorkspace(user, "editor", initial(), { storage: storage(), api: fakeAPI({
    update: async () => { throw new ApiError("Changed", 409, "conflict", null) },
    create: async value => { body = value; return completion.promise },
  }) })
  await workspace.openProject(id)
  workspace.setName("Before copy"); await workspace.save()
  const pending = workspace.saveCopy()
  workspace.setName("Edited during copy")
  completion.resolve({ ...project(body.topology), ...body })
  assert.equal(await pending, true)
  assert.equal(workspace.getSnapshot().name, "Edited during copy")
  assert.equal(workspace.getSnapshot().saveConflict, false)
  assert.equal(workspace.isDirty(), true)
})

test("missing and unsafe server revisions never replace a draft or allow an unchecked update", async () => {
  for (const revision of [undefined, 0, -1, 1.5, "1", Number.MAX_SAFE_INTEGER + 1]) {
    let updates = 0
    const workspace = new ProjectWorkspace(user, "editor", initial(), { storage: storage(), api: fakeAPI({
      get: async () => ({ ...project(), revision }),
      update: async () => { updates++; return project() },
    }) })
    workspace.setName("Local draft")
    const nodes = workspace.getSnapshot().nodes
    assert.equal(await workspace.openProject(id), false)
    assert.match(workspace.getSnapshot().error, /invalid project revision/)
    assert.equal(workspace.getSnapshot().nodes, nodes)
    assert.equal(workspace.getSnapshot().project, null)
    assert.equal(updates, 0)
  }
})

function savedRevision(revision=1,overrides={}) {
 const p=project()
 return {project_id:id,revision,name:"Historical "+revision,description:"Saved description",status:"draft",topology:p.topology,created_at:p.created_at,...overrides}
}
test("browsing and paginating history never replaces a dirty graph or its loaded revision",async()=>{
 const calls=[]
 const workspace=new ProjectWorkspace(user,"editor",initial(),{storage:storage(),api:fakeAPI({
  get:async()=>({...project(),revision:3}),
  history:async(projectId,before)=>{calls.push([projectId,before]);return before?{items:[savedRevision(1)]}:{items:[savedRevision(3),savedRevision(2)],next_before:2}},
  revision:async(_id,revision)=>savedRevision(revision),
 })})
 await workspace.openProject(id);workspace.setName("Unsaved local draft")
 const before=workspace.getSnapshot()
 assert.equal(await workspace.loadHistory(),true)
 assert.equal(await workspace.loadHistory(true),true)
 assert.deepEqual(calls,[[id,undefined],[id,2]])
 assert.deepEqual(workspace.getSnapshot().revisions.map(v=>v.revision),[3,2,1])
 assert.equal(await workspace.previewRevision(1),true)
 assert.equal(workspace.getSnapshot().selectedRevision.revision,1)
 assert.equal(workspace.getSnapshot().nodes,before.nodes)
 assert.equal(workspace.getSnapshot().baseline,before.baseline)
 assert.equal(workspace.getSnapshot().project.revision,3)
 assert.equal(workspace.getSnapshot().name,"Unsaved local draft")
 assert.equal(workspace.isDirty(),true)
})
test("restoring content uses the editor revision and activates the returned new revision",async()=>{
 const calls=[]
 const old=savedRevision(1)
 const workspace=new ProjectWorkspace(user,"editor",initial(),{storage:storage(),api:fakeAPI({
  get:async()=>({...project(),revision:3}),
  restore:async(projectId,revision,expected,options)=>{calls.push([projectId,revision,expected,options.signal]);return {...project(old.topology),name:old.name,description:old.description,revision:4}},
 })})
 await workspace.openProject(id);workspace.setName("Confirmed discarded draft")
 assert.equal(await workspace.restoreRevision(1),true)
 assert.equal(calls[0][2],3)
 assert.equal(calls[0][0],id)
 assert.equal(calls[0][1],1)
 assert.ok(calls[0][3] instanceof AbortSignal)
 assert.equal(workspace.getSnapshot().project.revision,4)
 assert.equal(workspace.getSnapshot().name,old.name)
 assert.equal(workspace.getSnapshot().selectedRevision,null)
 assert.equal(workspace.isDirty(),false)
 assert.match(workspace.getSnapshot().notice,/1 restored as revision 4/)
})
test("failed and stale restores keep local edits; stale restores enter conflict recovery",async()=>{
 for(const status of [503,409]){
  let calls=0
  const workspace=new ProjectWorkspace(user,"editor",initial(),{storage:storage(),api:fakeAPI({
   restore:async()=>{calls++;throw new ApiError("Restore unavailable",status,status===409?"conflict":"internal_error","restore-request")},
  })})
  await workspace.openProject(id);workspace.setName("Keep my draft")
  workspace.setViewport({x:10,y:20,zoom:2})
  const before=workspace.getSnapshot()
  assert.equal(await workspace.restoreRevision(1),false)
  assert.equal(workspace.getSnapshot().name,"Keep my draft")
  assert.equal(workspace.getSnapshot().nodes,before.nodes)
  assert.equal(workspace.getSnapshot().project,before.project)
  assert.equal(workspace.getSnapshot().baseline,before.baseline)
  assert.deepEqual(workspace.getViewport(),{x:10,y:20,zoom:2})
  assert.match(workspace.getSnapshot().error,/restore-request/)
  assert.equal(workspace.getSnapshot().saveConflict,status===409)
  if(status===409){assert.equal(await workspace.restoreRevision(1),false);assert.equal(calls,1)}
 }
 const viewer=new ProjectWorkspace(user,"viewer",initial(),{storage:storage(),api:fakeAPI({restore:async()=>{throw new Error("viewer wrote")}})})
 await viewer.openProject(id)
 assert.equal(await viewer.restoreRevision(1),false)
})
test("history and restore responses after disposal cannot change the editor",async()=>{
 for(const operation of ["history","revision","restore"]){
  const completion=deferred()
  const api=fakeAPI({[operation]:async()=>completion.promise})
  const workspace=new ProjectWorkspace(user,"editor",initial(),{storage:storage(),api})
  await workspace.openProject(id)
  const pending=operation==="history"?workspace.loadHistory():operation==="revision"?workspace.previewRevision(1):workspace.restoreRevision(1)
  workspace.dispose();const before=workspace.getSnapshot()
  completion.resolve(operation==="history"?{items:[savedRevision()]}:operation==="revision"?savedRevision():{...project(),revision:2})
  assert.equal(await pending,false)
  assert.equal(workspace.getSnapshot(),before)
 }
})
test("malformed or foreign history cannot replace existing editor data",async()=>{
 for(const page of [
  {items:[savedRevision(1,{project_id:"foreign"})]},
  {items:[savedRevision(1),savedRevision(2)]},
  {items:[savedRevision(2)],next_before:3},
  {items:[],next_before:1},
 ]){
  const workspace=new ProjectWorkspace(user,"editor",initial(),{storage:storage(),api:fakeAPI({history:async()=>page})})
  await workspace.openProject(id);workspace.setName("Keep")
  assert.equal(await workspace.loadHistory(),false)
  assert.equal(workspace.getSnapshot().name,"Keep")
  assert.deepEqual(workspace.getSnapshot().revisions,[])
  assert.equal(workspace.isDirty(),true)
 }
 for(const value of [
  savedRevision(1,{topology:{nodes:null,edges:[]}}),
  savedRevision(1,{project_id:"foreign"}),
  savedRevision(2),
 ]){
  const workspace=new ProjectWorkspace(user,"editor",initial(),{storage:storage(),api:fakeAPI({revision:async()=>value})})
  await workspace.openProject(id);workspace.setName("Local edits")
  const nodes=workspace.getSnapshot().nodes
  assert.equal(await workspace.previewRevision(1),false)
  assert.equal(workspace.getSnapshot().selectedRevision,null)
  assert.equal(workspace.getSnapshot().nodes,nodes)
  assert.equal(workspace.getSnapshot().name,"Local edits")
 }

})

test("a conflicting delete retains the active draft and requires conflict resolution", async () => {
 const selection = storage(), calls = []
 const workspace = new ProjectWorkspace(user,"editor",initial(),{storage:selection,api:fakeAPI({
  delete: async (projectId, revision) => {
   calls.push([projectId,revision])
   throw new ApiError("Project changed",409,"conflict","delete-conflict")
  },
 })})
 await workspace.openProject(id)
 workspace.setName("Keep my draft")
 const before=workspace.getSnapshot()
 assert.equal(await workspace.deleteProject(id,1),false)
 const after=workspace.getSnapshot()
 assert.deepEqual(calls,[[id,1]])
 assert.equal(after.project,before.project)
 assert.equal(after.nodes,before.nodes)
 assert.equal(after.name,"Keep my draft")
 assert.equal(selection.getItem(key),id)
 assert.equal(after.saveConflict,true)
 assert.match(after.error,/delete-conflict/)
})

test("list deletion uses the confirmed revision and the target project role", async () => {
 const other={...project(),id:"84206b81-3403-4b05-a2c4-a21766a74183",revision:6}
 const team={...project(),team_id:"70fedbd4-1bbf-4f93-8771-958a3b0dd756",access_role:"viewer"}
 const calls=[]
 const workspace=new ProjectWorkspace(user,"editor",initial(),{storage:storage(),api:fakeAPI({
  get:async()=>team,list:async()=>[team,other],
  delete:async (...args)=>{calls.push(args.slice(0,2))},
 })})
 await workspace.openProject(id)
 await workspace.loadList()
 assert.equal(await workspace.deleteProject(id,1),false)
 assert.equal(await workspace.deleteProject(other.id,5),true)
 assert.deepEqual(calls,[[other.id,5]])
 assert.equal(workspace.getSnapshot().project.id,id)
 assert.equal(workspace.getSnapshot().projects.length,1)
 for(const revision of [0,-1,NaN,Infinity]){
  assert.equal(await workspace.deleteProject(id,revision),false)
 }
 assert.equal(await workspace.deleteProject("unknown",1),false)
 assert.equal(calls.length,1)
})
