const { test, beforeEach, afterEach } = require("node:test")
const assert = require("node:assert/strict")
const auth = require("./auth.ts")
const { ApiError } = require("./http.ts")
const id = "2b0abc58-1df2-4f5e-9f11-9a529ef2c023"
const profile = (overrides = {}) => ({ user: { id, email: "РїРѕР»СЊР·РѕРІР°С‚РµР»СЊ@example.com", role: "editor", expires_at: new Date(Date.now()+3600000).toISOString(), ...overrides }, csrf_token: "c".repeat(43) })
let saved
beforeEach(() => {
 saved = { window:global.window, document:global.document, storage:global.localStorage }
 global.window = new EventTarget()
 global.document = new EventTarget()
 global.localStorage = { removeItem() {}, setItem() { assert.fail("credentials must never be stored") }, getItem() { assert.fail("legacy credentials must never be read") } }
 auth.clearSession()
})
afterEach(() => { global.window=saved.window;global.document=saved.document;global.localStorage=saved.storage })

test("server snapshots never disclose browser identity", () => {
 global.window = undefined
 assert.equal(auth.getServerSession(),undefined)
 assert.equal(auth.getSession(),undefined)
})
test("cookie login uses shared DTOs and never returns or stores a browser JWT",async(t)=>{
 const calls=[]
 t.mock.method(global,"fetch",async(url,init)=>{calls.push({url,init});return Response.json(profile())})
 await auth.loginRequest("user@example.com","fixture-password")
 assert.equal(calls[0].url,"/api/v1/auth/session")
 assert.equal(calls[0].init.headers.get("Authorization"),null)
 assert.equal(calls[0].init.headers.get("X-Helmsman-CSRF"),"login")
 assert.equal(calls[0].init.credentials,"same-origin")
 assert.equal(auth.getSession().user.email,"РїРѕР»СЊР·РѕРІР°С‚РµР»СЊ@example.com")
 assert.equal(auth.getSession().csrfToken,"c".repeat(43))
 assert.equal(Object.hasOwn(auth.getSession(),"token"),false)
})
test("malformed, expired and unknown-role session identities fail closed",async(t)=>{
 for(const value of [profile({role:"owner"}),profile({id:"all"}),profile({email:""}),profile({expires_at:"bad"}),profile({expires_at:new Date(0).toISOString()}),{...profile(),csrf_token:"bad"},{...profile(),csrf_token:123},profile({expires_at:2080})]){
  t.mock.method(global,"fetch",async()=>Response.json(value))
  await assert.rejects(auth.refreshSession(),/invalid browser session/)
  assert.equal(auth.getSession(),null)
 }
})
test("logout revokes remotely before clearing local identity; an outage preserves it",async(t)=>{
 t.mock.method(global,"fetch",async()=>Response.json(profile()));await auth.loginRequest("u@example.com","fixture-password")
 const original=auth.getSession()
 t.mock.method(global,"fetch",async()=>Response.json({error:{code:"internal_error",message:"logout unavailable"}},{status:503}))
 await assert.rejects(auth.logoutRequest(),error=>error instanceof ApiError&&error.status===503)
 assert.equal(auth.getSession(),original)
 t.mock.method(global,"fetch",async(url,init)=>{
  assert.equal(init.method,"DELETE");assert.equal(init.headers.get("X-Helmsman-CSRF"),original.csrfToken)
  assert.equal(auth.getSession(),original)
  return new Response(null,{status:204})
 })
 await auth.logoutRequest();assert.equal(auth.getSession(),null)
})
test("an unauthenticated refresh clears the profile, while an outage does not",async(t)=>{
 t.mock.method(global,"fetch",async()=>Response.json(profile()));await auth.refreshSession()
 t.mock.method(global,"fetch",async()=>new Response(null,{status:503}))
 await assert.rejects(auth.refreshSession());assert.ok(auth.getSession())
 t.mock.method(global,"fetch",async()=>new Response(null,{status:401}))
 await auth.refreshSession();assert.equal(auth.getSession(),null)
})
test("late profile responses cannot restore a logged-out session",async(t)=>{
 t.mock.method(global,"fetch",async()=>Response.json(profile()));await auth.loginRequest("u@example.com","fixture-password")
 let finish
 t.mock.method(global,"fetch",async(url,init)=>init.method==="DELETE"?new Response(null,{status:204}):new Promise(resolve=>{finish=resolve}))
 const pending=auth.refreshSession();await auth.logoutRequest()
 finish(Response.json(profile()));await pending
 assert.equal(auth.getSession(),null)
})
test("profile changes notify subscribers without exposing a credential",async(t)=>{
 const changes=[];const stop=auth.subscribeSession(()=>changes.push(auth.getSession()))
 t.mock.method(global,"fetch",async()=>Response.json(profile()));await auth.refreshSession();auth.clearSession();stop();auth.clearSession()
 assert.equal(changes.length,2);assert.equal(changes[1],null)
})
test("focus and cross-tab messages reload the server session and clean up listeners",async(t)=>{
 const oldChannel=global.BroadcastChannel
 class Channel{constructor(){Channel.active=this}postMessage(){}close(){this.closed=true}}
 global.BroadcastChannel=Channel
 let calls=0
 const removed=[]
 global.localStorage.removeItem=key=>removed.push(key)
 t.mock.method(global,"fetch",async()=>{calls++;return Response.json(profile({role:calls===1?"viewer":"editor"}))})
 const failures=[];const stop=auth.watchBrowserSession(error=>failures.push(error))
 await new Promise(setImmediate)
 assert.equal(auth.getSession().user.role,"viewer")
 Channel.active.onmessage();await new Promise(setImmediate)
 assert.equal(auth.getSession().user.role,"editor")
 window.dispatchEvent(new Event("focus"));await new Promise(setImmediate)
 assert.equal(calls,3);assert.deepEqual(removed,["helmsman_token"])
 const active=Channel.active;stop();window.dispatchEvent(new Event("focus"));await new Promise(setImmediate)
 assert.equal(calls,3);assert.equal(active.closed,true);assert.deepEqual(failures,[])
 global.BroadcastChannel=oldChannel
})
