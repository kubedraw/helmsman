const {test}=require("node:test")
const assert=require("node:assert/strict")
const {createHash}=require("node:crypto")
const {listProjectBundles,createProjectBundle,deleteProjectBundle,downloadProjectBundle,validatePackage}=require("./project-bundles.ts")
const {publishSession,getSession}=require("./session-state.ts")
const {ApiError}=require("./http.ts")
const id="28d7b9dc-e2a0-4f83-9cdb-16b34d75aabb"
const project="38d7b9dc-e2a0-4f83-9cdb-16b34d75aabb"
const user="2b0abc58-1df2-4f5e-9f11-9a529ef2c023"
const digest=bytes=>createHash("sha256").update(bytes).digest("hex")
const bytes=Buffer.from("persisted archive bytes")
const meta=()=>({id,project_id:project,revision:3,project_name:"Saved",created_by:user,created_at:new Date().toISOString(),topology_hash:"a".repeat(64),catalog_revision:"test-catalog",bundle_version:"1",sha256:digest(bytes),size:bytes.length,file_count:1})
function identity(t){
 const previous=global.window;global.window=new EventTarget()
 t.after(()=>{global.window=previous})
 publishSession({user:{id:user,email:"u@example.test",role:"editor",expiresAt:Date.now()+3600000},csrfToken:"c".repeat(43)})
}
function headers(value=meta()){return {"X-Artifact-SHA256":value.sha256,"X-Project-ID":value.project_id,"X-Project-Revision":String(value.revision),"Content-Length":String(value.size)}}
test("saved package creation sends only a revision and cookie CSRF; list and delete use IDs",async t=>{
 identity(t);const calls=[]
 t.mock.method(global,"fetch",async(url,init)=>{calls.push({url,init});return init.method==="DELETE"?new Response(null,{status:204}):Response.json(init.method==="POST"?meta():[meta()])})
 await listProjectBundles(project)
 const value=await createProjectBundle(project,3)
 assert.equal(value.revision,3)
 await deleteProjectBundle(id)
 assert.deepEqual(calls.map(call=>call.url),["/api/v1/projects/"+project+"/bundles","/api/v1/projects/"+project+"/bundles","/api/v1/project-bundles/"+id])
 assert.deepEqual(JSON.parse(calls[1].init.body),{revision:3})
 assert.equal(calls[1].init.headers.get("X-Helmsman-CSRF"),"c".repeat(43))
 assert.equal(calls[1].init.headers.get("Authorization"),null)
 assert.equal(calls[1].init.credentials,"same-origin")
})
test("downloads preserve exact recorded bytes after the graph has changed",async t=>{
 identity(t)
 t.mock.method(global,"fetch",async(url,init)=>{assert.equal(url,"/api/v1/project-bundles/"+id+"/download");assert.equal(init.credentials,"same-origin");return new Response(bytes,{headers:headers()})})
 const blob=await downloadProjectBundle(meta())
 assert.deepEqual(Buffer.from(await blob.arrayBuffer()),bytes)
 assert.equal(blob.type,"application/x-tar")
})
test("size, checksum and provenance failures cannot yield a downloadable blob",async t=>{
 const value=meta()
 for(const response of [
  ()=>new Response(bytes,{headers:{...headers(),"X-Project-Revision":"4"}}),
  ()=>new Response(bytes,{headers:{...headers(),"X-Project-ID":user}}),
  ()=>new Response(bytes,{headers:{...headers(),"X-Artifact-SHA256":"b".repeat(64)}}),
  ()=>new Response(bytes,{headers:{...headers(),"Content-Length":"999"}}),
  ()=>new Response(Buffer.alloc(bytes.length,120),{headers:headers()}),
  ()=>new Response(bytes.subarray(0,3),{headers:headers()}),
  ()=>new Response(Buffer.concat([bytes,Buffer.from("extra")]),{headers:headers()}),
 ]){
  t.mock.method(global,"fetch",async()=>response())
  await assert.rejects(downloadProjectBundle(value),/metadata|checksum|incomplete|exceeds/)
 }
})
test("invalid metadata, foreign lists and unsupported archive sizes fail before allocation",async t=>{
 for(const patch of [{size:48*1024*1024+1},{size:-1},{revision:0},{file_count:10001},{sha256:"bad"},{created_at:null}]){
  assert.throws(()=>validatePackage({...meta(),...patch}),/invalid package metadata/)
 }
 t.mock.method(global,"fetch",async()=>Response.json([{...meta(),project_id:user}]))
 await assert.rejects(listProjectBundles(project),/another project/)
 t.mock.method(global,"fetch",async()=>Response.json({...meta(),revision:4}))
 await assert.rejects(createProjectBundle(project,3),/another project revision/)
})
test("streamed excess bytes are cancelled immediately and aborted downloads never publish data",async t=>{
 let cancelled=false
 const value=meta()
 t.mock.method(global,"fetch",async()=>new Response(new ReadableStream({
  start(controller){controller.enqueue(Buffer.alloc(bytes.length+1))},
  cancel(){cancelled=true},
 }),{headers:headers()}))
 await assert.rejects(downloadProjectBundle(value),/exceeds/)
 assert.equal(cancelled,true)
 const controller=new AbortController();controller.abort()
 t.mock.method(global,"fetch",async()=>new Response(bytes,{headers:headers()}))
 await assert.rejects(downloadProjectBundle(value,controller.signal),{name:"AbortError"})
})
test("binary errors keep API request IDs; an old 401 cannot clear a newer login",async t=>{
 identity(t)
 t.mock.method(global,"fetch",async()=>Response.json({error:{code:"internal_error",message:"Storage unavailable"},request_id:"bundle-request"},{status:503}))
 await assert.rejects(downloadProjectBundle(meta()),error=>error instanceof ApiError && error.requestId==="bundle-request")
 let finish
 t.mock.method(global,"fetch",async()=>new Promise(resolve=>{finish=resolve}))
 const pending=downloadProjectBundle(meta())
 publishSession({user:{id:user,email:"new@example.test",role:"editor",expiresAt:Date.now()+3600000},csrfToken:"n".repeat(43)})
 finish(Response.json({error:{code:"unauthorized",message:"Expired"},request_id:"old-request"},{status:401}))
 await assert.rejects(pending,ApiError)
 assert.equal(getSession().user.email,"new@example.test")
})
