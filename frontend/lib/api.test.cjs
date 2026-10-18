const { test } = require("node:test")
const assert = require("node:assert/strict")
const { loginRequest, registerRequest } = require("./auth.ts")
const { publishSession, getSession } = require("./session-state.ts")
const setIdentity = () => publishSession({user:{id:"2b0abc58-1df2-4f5e-9f11-9a529ef2c023",email:"u@example.com",role:"editor",expiresAt:Date.now()+3600000},csrfToken:"c".repeat(43)})
const { ApiError } = require("./http.ts")
const api = require("./api.ts")

function browser(t) {
  const values = new Map()
  const previousWindow = global.window
  const previousStorage = global.localStorage
  global.window = new EventTarget()
  global.localStorage = {
    getItem: (key) => values.get(key) ?? null,
    setItem: (key, value) => values.set(key, value),
    removeItem: (key) => values.delete(key),
  }
  t.after(() => { global.window = previousWindow; global.localStorage = previousStorage })
}

test("auth and protected endpoints consistently use /api/v1 and shared DTOs", async (t) => {
  browser(t)
  const calls = []
  t.mock.method(global, "fetch", async (url, init) => {
    calls.push({ url, init, body: init.body ? JSON.parse(init.body) : undefined })
    return Response.json({user:{id:"2b0abc58-1df2-4f5e-9f11-9a529ef2c023",email:"u@example.com",role:"editor",expires_at:new Date(Date.now()+3600000).toISOString()},csrf_token:"c".repeat(43)})
  })
  await loginRequest("u@example.com", "password")
  await registerRequest("u@example.com", "long-password")
  setIdentity("signed-token")
  const topology = { nodes: [{ id: "cp", type: "control-plane", name: "cp", properties: { k8sVersion: "1.31.0" } }], edges: [] }
  await api.validateTopologyRemote(topology)
  await api.generateFromTopology(topology)
  await api.fetchCatalog()
  await api.createProject({ name: "project", topology })
  await api.updateProject("project-id", { description: "", topology: null, expected_revision: 3 })
  await api.listProjects()
  await api.getProject("project/id")
  await api.analyzeTopology(topology)
  await api.applyCommand({ host: "host", user: "operator", key: "key", command: "true" })
  assert.deepEqual(calls.map((call) => call.url), [
    "/api/v1/auth/session", "/api/v1/auth/register", "/api/v1/validate",
    "/api/v1/generate", "/api/v1/catalog", "/api/v1/projects", "/api/v1/projects/project-id",
    "/api/v1/projects", "/api/v1/projects/project%2Fid", "/api/v1/analyze", "/api/v1/apply",
  ])
  assert.equal(calls[0].init.headers.get("Authorization"), null)
  assert.equal(calls[2].init.headers.get("Authorization"), null)
  assert.equal(calls[2].init.headers.get("X-Helmsman-CSRF"),"c".repeat(43))
  assert.equal(calls[2].init.credentials,"same-origin")
  assert.deepEqual(calls[2].body, { topology })
  assert.deepEqual(calls[3].body, { topology })
  assert.deepEqual(calls[6].body, { description: "", topology: null, expected_revision: 3 })
  assert.equal(calls[8].init.method ?? "GET", "GET")
  assert.deepEqual(calls[9].body, { topology })
  assert.deepEqual(calls[10].body, { host: "host", user: "operator", key: "key", command: "true" })
})

test("structured API errors preserve code, request ID and field details; 401 clears the session", async (t) => {
  browser(t)
  const requestId = "2b0abc58-1df2-4f5e-9f11-9a529ef2c023"
  const error = { code: "unauthorized", message: "session expired", details: [{ field: "token", message: "expired" }] }
  t.mock.method(global, "fetch", async () => Response.json({ error, request_id: requestId }, { status: 401, headers: { "X-Request-ID": requestId } }))
  setIdentity("expired")
  await assert.rejects(api.fetchCatalog(), (failure) => {
    assert.ok(failure instanceof ApiError)
    assert.equal(failure.message, error.message)
    assert.equal(failure.status, 401)
    assert.equal(failure.code, error.code)
    assert.equal(failure.requestId, requestId)
    assert.deepEqual(failure.details, error.details)
    return true
  })
  assert.equal(getSession(), null)
})

test("auth uses the same error parser and forbidden responses retain a valid session", async (t) => {
  browser(t)
  t.mock.method(global, "fetch", async () => Response.json({
    error: { code: "forbidden", message: "insufficient permissions" },
    request_id: "2b0abc58-1df2-4f5e-9f11-9a529ef2c023",
  }, { status: 403 }))
  setIdentity("valid")
  await assert.rejects(registerRequest("u@example.com", "long-password"), (error) => error instanceof ApiError && error.code === "forbidden")
  await assert.rejects(api.generateFromTopology({ nodes: [], edges: [] }), (error) => error instanceof ApiError && error.status === 403)
  assert.ok(getSession())
})

test("non-JSON failures have a safe fallback and DELETE 204 returns no body", async (t) => {
  browser(t)
  t.mock.method(global, "fetch", async () => new Response("<html>proxy details</html>", { status: 502 }))
  await assert.rejects(api.fetchCatalog(), (error) => error.code === "http_error" && !error.message.includes("html"))
  t.mock.method(global, "fetch", async () => new Response(null, { status: 204 }))
  assert.equal(await api.deleteProject("project-id", 4), undefined)
})

test("React Flow conversion produces API node/edge DTOs and string properties", () => {
  const topology = api.toBackendTopology([
    { id: "lb", data: { kind: "load-balancer", label: "Balancer", config: { vip: "10.0.0.5", port: 6443 } } },
  ], [{ id: "link", source: "lb", target: "cp" }])
  assert.deepEqual(topology, {
    nodes: [{ id: "lb", type: "load-balancer", name: "Balancer", ip: "10.0.0.5", properties: { vip: "10.0.0.5", port: "6443" } }],
    edges: [{ id: "link", source: "lb", target: "cp" }],
  })
})

test("standalone build keeps the API upstream runtime-configurable", async () => {
  const {default: config} = await import("../next.config.mjs")
  assert.equal(config.output, "standalone")
  assert.equal(config.rewrites, undefined)
})

test("generation overrides are explicit and analysis/generation support cancellation", async (t) => {
  browser(t)
  const calls = []
  t.mock.method(global, "fetch", async (_url, init) => { calls.push(init); return Response.json({}) })
  const graph = { nodes: [], edges: [] }
  const controller = new AbortController()
  await api.generateFromTopology(graph, "v1.35.9", { signal: controller.signal })
  await api.analyzeTopology(graph, { signal: controller.signal })
  assert.deepEqual(JSON.parse(calls[0].body), { topology: graph, kubernetes_version: "v1.35.9" })
  assert.equal(calls[0].signal, controller.signal)
  assert.equal(calls[1].signal, controller.signal)
})

test("an old API 401 cannot clear a newer browser sign-in",async(t)=>{
 browser(t);setIdentity()
 let finish
 t.mock.method(global,"fetch",async()=>new Promise(resolve=>{finish=resolve}))
 const oldRequest=api.fetchCatalog()
 setIdentity()
 finish(new Response(null,{status:401}))
 await assert.rejects(oldRequest)
 assert.ok(getSession(),"late 401 cleared the new identity")
})

test("history uses typed paths, cursor pagination and the current revision for restore", async t => {
  browser(t); setIdentity()
  const calls=[]
  t.mock.method(global,"fetch",async(url,init)=>{calls.push({url,init});return Response.json({})})
  const controller=new AbortController()
  await api.listProjectRevisions("project/id",undefined,{signal:controller.signal})
  await api.listProjectRevisions("project/id",7,{signal:controller.signal})
  await api.getProjectRevision("project/id",3,{signal:controller.signal})
  await api.restoreProjectRevision("project/id",3,9,{signal:controller.signal})
  assert.deepEqual(calls.map(value=>value.url),[
    "/api/v1/projects/project%2Fid/revisions",
    "/api/v1/projects/project%2Fid/revisions?before=7",
    "/api/v1/projects/project%2Fid/revisions/3",
    "/api/v1/projects/project%2Fid/revisions/3/restore",
  ])
  assert.deepEqual(JSON.parse(calls[3].init.body),{expected_revision:9})
  assert.equal(calls[3].init.method,"POST")
  assert.equal(calls[3].init.headers.get("X-Helmsman-CSRF"),"c".repeat(43))
  assert.ok(calls.every(value=>value.init.signal===controller.signal))
})

test("project deletion sends the confirmed revision with CSRF and cancellation", async t => {
 browser(t); setIdentity()
 const controller = new AbortController()
 t.mock.method(global, "fetch", async (url, init) => {
  assert.equal(url, "/api/v1/projects/project%2Fid?expected_revision=4")
  assert.equal(init.method, "DELETE")
  assert.equal(init.body, undefined)
  assert.equal(init.signal, controller.signal)
  assert.equal(init.headers.get("X-Helmsman-CSRF"), "c".repeat(43))
  return new Response(null, {status:204})
 })
 await api.deleteProject("project/id", 4, {signal:controller.signal})
})
