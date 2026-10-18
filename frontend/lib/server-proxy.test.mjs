import { test } from "node:test"
import assert from "node:assert/strict"
import {createHash} from "node:crypto"
import {downloadProjectBundle} from "./project-bundles.ts"
import { proxyAPI } from "./server-proxy.ts"
test("API proxy uses runtime origin and preserves OIDC cookies, redirects and request ID",async()=>{
 const req=new Request("http://frontend.test/api/v1/auth/oidc/login",{headers:{Cookie:"helmsman_oidc=state",Authorization:"Bearer fixture"}})
 let seen
 const response=await proxyAPI(req,["auth","oidc","login"],{backend:"http://internal.test:8000",fetcher:async(url,init)=>{seen={url:String(url),init};return new Response(null,{status:302,headers:{Location:"https://idp.test/login","Set-Cookie":"helmsman_oidc=state; HttpOnly; SameSite=Lax"}})}})
 assert.equal(seen.url,"http://internal.test:8000/api/v1/auth/oidc/login");assert.equal(seen.init.redirect,"manual");assert.equal(seen.init.headers.get("Cookie"),"helmsman_oidc=state")
 assert.equal(response.status,302);assert.equal(response.headers.get("Location"),"https://idp.test/login");assert.match(response.headers.get("Set-Cookie"),/HttpOnly/);assert.ok(response.headers.get("X-Request-ID"))
})
test("API proxy bounds chunked uploads before forwarding and rejects escaping paths",async()=>{
 let calls=0;const fetcher=async()=>{calls++;return new Response("ok")}
 const oversized=new Request("http://frontend.test/api/v1/projects",{method:"POST",body:new ReadableStream({start(c){c.enqueue(new Uint8Array(8));c.close()}}),duplex:"half"})
 assert.equal((await proxyAPI(oversized,["projects"],{maxBytes:4,fetcher})).status,413);assert.equal(calls,0)
 assert.equal((await proxyAPI(new Request("http://frontend.test"),["..","internal"],{fetcher})).status,400);assert.equal(calls,0)
})
test("SSE and artifact downloads stay streamed with their checksum and cursor",async()=>{
 let controller
 const source=new ReadableStream({start(c){controller=c;c.enqueue(new TextEncoder().encode("data: first\n\n"))}})
 const response=await proxyAPI(new Request("http://frontend.test",{headers:{"Last-Event-ID":"7"}}),["jobs","id","events"],{fetcher:async(_,init)=>{assert.equal(init.headers.get("Last-Event-ID"),"7");return new Response(source,{headers:{"Content-Type":"text/event-stream","X-Artifact-SHA256":"checksum"}})}})
 assert.equal(response.headers.get("Content-Type"),"text/event-stream");assert.equal(response.headers.get("X-Artifact-SHA256"),"checksum")
 const reader=response.body.getReader();assert.equal(new TextDecoder().decode((await reader.read()).value),"data: first\n\n");controller.close();assert.equal((await reader.read()).done,true)
})

test("API proxy forwards binary chunk views in an ArrayBuffer without padding or truncation", async () => {
 const shared = new Uint8Array(new SharedArrayBuffer(6))
 shared.set([99, 0, 255, 195, 98, 97])
 const expected = Uint8Array.of(0, 255, 195, 169, 10)
 const request = new Request("http://frontend.test/api/v1/projects", {
  method: "POST",
  headers: { "Content-Type": "application/octet-stream" },
  body: new ReadableStream({ start(controller) {
   controller.enqueue(shared.subarray(1, 4))
   controller.enqueue(Uint8Array.of(169, 10))
   controller.close()
  } }),
  duplex: "half",
 })
 let calls = 0
 const response = await proxyAPI(request, ["projects"], {
  maxBytes: expected.byteLength,
  fetcher: async (url, init) => {
   calls++
   assert.ok(init.body.buffer instanceof ArrayBuffer)
   assert.equal(init.headers.get("Content-Type"), "application/octet-stream")
   const forwarded = new Request(url, init)
   assert.deepEqual(new Uint8Array(await forwarded.arrayBuffer()), expected)
   return Response.json({ saved: true })
  },
 })
 assert.equal(calls, 1)
 assert.equal(response.status, 200)
 assert.deepEqual(await response.json(), { saved: true })
})

test("cookie writes preserve the configured origin, CSRF token and all Set-Cookie headers",async()=>{
 const request=new Request("https://ui.test/api/v1/auth/session",{method:"POST",headers:{"Origin":"https://ui.test","X-Helmsman-CSRF":"login","Sec-Fetch-Site":"same-origin","Content-Type":"application/json"},body:"{}"})
 const response=await proxyAPI(request,["auth","session"],{backend:"http://backend.test",fetcher:async(_,init)=>{
  assert.equal(init.headers.get("Origin"),"https://ui.test")
  assert.equal(init.headers.get("X-Helmsman-CSRF"),"login")
  assert.equal(init.headers.get("Sec-Fetch-Site"),"same-origin")
  const headers=new Headers({"Content-Type":"application/json","Cache-Control":"no-store"})
  headers.append("Set-Cookie","__Host-helmsman_session=fixture; Path=/; HttpOnly; Secure; SameSite=Lax")
  headers.append("Set-Cookie","helmsman_oidc_state=; Path=/api/v1/auth/oidc; Max-Age=0; HttpOnly; Secure")
  return new Response("{}",{headers})
 }})
 assert.equal(response.headers.getSetCookie().length,2)
 assert.equal(response.headers.get("Cache-Control"),"no-store")
 assert.ok(response.headers.getSetCookie().some(value=>value.includes("HttpOnly")&&value.includes("Secure")))
})

test("the package client receives checksum, revision and exact archive bytes through the real proxy",async t=>{
 const body=Uint8Array.of(0,255,42,9)
 const project="28d7b9dc-e2a0-4f83-9cdb-16b34d75aabb"
 const id="28d7b9dc-e2a0-4f83-9cdb-16b34d75aacc"
 const sha=createHash("sha256").update(body).digest("hex")
 const metadata={id,project_id:project,revision:7,created_by:project,project_name:"Cluster",created_at:"2026-10-18T00:00:00Z",
  sha256:sha,topology_hash:sha,size:body.length,file_count:1,catalog_revision:"fixture",bundle_version:"1"}
 t.mock.method(global,"fetch",async(url,init)=>proxyAPI(new Request("http://frontend.test"+url,init),["project-bundles",id,"download"],{
  fetcher:async(_url,options)=>{
   assert.equal(options.headers.get("X-Project-ID"),null,"clients must not inject provenance upstream")
   return new Response(body,{headers:{"Content-Type":"application/x-tar","Content-Length":String(body.length),"X-Artifact-SHA256":sha,
    "X-Project-ID":project,"X-Project-Revision":"7","X-Content-Type-Options":"nosniff"}})
  },
 }))
 assert.deepEqual(new Uint8Array(await (await downloadProjectBundle(metadata)).arrayBuffer()),body)
})

test("the proxy keeps provenance and nosniff but does not forward a compressed wire length for decoded bytes",async()=>{
 const response=await proxyAPI(new Request("http://frontend.test"),["project-bundles","id","download"],{
  fetcher:async()=>new Response("decoded content",{headers:{"Content-Encoding":"gzip","Content-Length":"8",
   "X-Project-ID":"saved-project","X-Project-Revision":"3","X-Content-Type-Options":"nosniff"}}),
 })
 assert.equal(response.headers.get("Content-Length"),null)
 assert.equal(response.headers.get("Content-Encoding"),null)
 assert.equal(response.headers.get("X-Project-ID"),"saved-project")
 assert.equal(response.headers.get("X-Project-Revision"),"3")
 assert.equal(response.headers.get("X-Content-Type-Options"),"nosniff")
 assert.equal(await response.text(),"decoded content")
})
