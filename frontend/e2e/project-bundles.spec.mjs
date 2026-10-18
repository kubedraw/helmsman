import {test,expect} from "@playwright/test"
import {mockBrowserSession} from "./session-fixture.mjs"
import {analysisResponse} from "./analysis-fixture.mjs"
import {bundleTar} from "../lib/artifacts.ts"
import {readFileSync} from "node:fs"
import {createHash,randomUUID} from "node:crypto"

const projectId="28d7b9dc-e2a0-4f83-9cdb-16b34d75aabb"
const userId="2b0abc58-1df2-4f5e-9f11-9a529ef2c023"
const requestId="7306d6c4-f70f-494c-85a5-1c17c684871a"
const catalog=JSON.parse(readFileSync(new URL("../../backend/shared/catalog/catalog.json",import.meta.url),"utf8"))
const topology=JSON.parse(readFileSync(new URL("../../backend/shared/topology/testdata/single.json",import.meta.url),"utf8"))
const hash=body=>createHash("sha256").update(body).digest("hex")
function savedPackage(revision=1){
 const source={project:{id:projectId,revision}}
 const content=JSON.stringify(source)+"\n"
 const archive=Buffer.from(bundleTar([{path:"manifest.json",mode:"0644",kind:"config",node_id:"",content,sha256:hash(content)}]))
 return {archive,meta:{id:randomUUID(),project_id:projectId,revision,project_name:"Saved cluster",created_by:userId,created_at:new Date().toISOString(),topology_hash:"a".repeat(64),catalog_revision:catalog.revision,bundle_version:"1",sha256:hash(archive),size:archive.length,file_count:1}}
}
async function setup(page,{role="editor",packages=[]}={}){
 let project={id:projectId,user_id:userId,revision:1,name:"Saved cluster",description:"",topology:structuredClone(topology),status:"draft",created_at:new Date().toISOString(),updated_at:new Date().toISOString()}
 const items=new Map(packages.map(value=>[value.meta.id,value]))
 const state={items,created:[],deleted:[],errors:[],corrupt:false,failCreate:false,failDelete:false}
 const browserSession=mockBrowserSession(role)
 await page.addInitScript(({userId,projectId})=>localStorage.setItem("helmsman:active-project:"+userId,projectId),{userId,projectId})
 page.on("pageerror",error=>state.errors.push(error.message))
 await page.route("**/api/v1/**",async route=>{
  if(await browserSession(route))return
  const request=route.request(),path=new URL(request.url()).pathname
  const json=(status,body)=>route.fulfill({status,contentType:"application/json",headers:{"X-Request-ID":requestId},body:JSON.stringify(body)})
  if(path==="/api/v1/catalog")return json(200,catalog)
  if(path==="/api/v1/analyze")return json(200,analysisResponse(request.postDataJSON().topology))
  if(path==="/api/v1/execution/capabilities")return json(200,{enabled:false})
  if(path==="/api/v1/projects/"+projectId){
   if(request.method()==="PUT"){
    const body=request.postDataJSON()
    if(body.expected_revision!==project.revision)return json(409,{error:{code:"conflict",message:"Project changed"},request_id:requestId})
    const {expected_revision,...fields}=body
    project={...project,...fields,revision:project.revision+1}
   }
   return json(200,project)
  }
  if(path==="/api/v1/projects/"+projectId+"/bundles"){
   if(request.method()==="GET")return json(200,[...items.values()].map(value=>value.meta))
   if(state.failCreate)return json(503,{error:{code:"internal_error",message:"Package storage unavailable"},request_id:requestId})
   const body=request.postDataJSON();state.created.push(body)
   expect(Object.keys(body)).toEqual(["revision"])
   const value=savedPackage(body.revision);items.set(value.meta.id,value)
   return json(201,value.meta)
  }
  const match=path.match(/^\/api\/v1\/project-bundles\/([^/]+)(\/download)?$/)
  if(match){
   const value=items.get(match[1])
   if(!value)return json(404,{error:{code:"not_found",message:"Package not found"},request_id:requestId})
   if(request.method()==="DELETE"){
    if(state.failDelete)return json(503,{error:{code:"internal_error",message:"Delete unavailable"},request_id:requestId})
    state.deleted.push(match[1]);items.delete(match[1]);return route.fulfill({status:204})
   }
   if(match[2])return route.fulfill({status:200,headers:{"Content-Type":"application/x-tar","X-Artifact-SHA256":value.meta.sha256,"X-Project-ID":projectId,"X-Project-Revision":String(value.meta.revision),"Content-Length":String(value.archive.length)},body:state.corrupt?Buffer.alloc(value.archive.length,120):value.archive})
   return json(200,value.meta)
  }
  throw new Error("Unexpected package fixture request "+path)
 })
 await page.goto("/")
 await expect(page.getByRole("textbox",{name:"Project name"})).toHaveValue("Saved cluster")
 return state
}
const bar=page=>page.getByRole("region",{name:"Project workspace"})
test("saved packages survive edits and reload, download exact bytes and require delete confirmation",async({page})=>{
 const state=await setup(page)
 await bar(page).getByRole("button",{name:"Packages",exact:true}).click()
 const dialog=page.getByRole("dialog",{name:"Saved packages"})
 await dialog.getByRole("button",{name:"Create from saved revision 1",exact:true}).click()
 await expect(dialog.getByRole("status")).toContainText("Package saved for revision 1")
 expect(state.created).toEqual([{revision:1}])
 const value=[...state.items.values()][0]
 const downloadEvent=page.waitForEvent("download")
 await dialog.getByRole("button",{name:"Download package "+value.meta.id}).click()
 const download=await downloadEvent
 expect(download.suggestedFilename()).toBe(value.meta.id+".tar")
 expect(readFileSync(await download.path())).toEqual(value.archive)
 await dialog.getByRole("button",{name:"Close dialog",exact:true}).click()
 await page.getByRole("textbox",{name:"Project description"}).fill("New unsaved graph metadata")
 await bar(page).getByRole("button",{name:"Packages",exact:true}).click()
 await expect(dialog.getByRole("button",{name:"Create from saved revision 1",exact:true})).toBeDisabled()
 await expect(dialog).toContainText("Save your project changes")
 await dialog.getByRole("button",{name:"Close dialog",exact:true}).click()
 await bar(page).getByRole("button",{name:"Save project",exact:true}).click()
 await expect(bar(page).getByRole("status")).toHaveText("Project saved.")
 await page.reload()
 await expect(page.getByRole("textbox",{name:"Project description"})).toHaveValue("New unsaved graph metadata")
 await bar(page).getByRole("button",{name:"Packages",exact:true}).click()
 await expect(dialog).toContainText("Revision 1")
 await expect(dialog.getByRole("button",{name:"Create from saved revision 2",exact:true})).toBeEnabled()
 await dialog.getByRole("button",{name:"Delete package "+value.meta.id}).click()
 const confirmation=page.getByRole("dialog",{name:"Delete saved package?"})
 await confirmation.getByRole("button",{name:"Cancel",exact:true}).click()
 expect(state.items.size).toBe(1)
 await dialog.getByRole("button",{name:"Delete package "+value.meta.id}).click()
 await confirmation.getByRole("button",{name:"Delete package",exact:true}).click()
 await expect(dialog).toContainText("No saved packages")
 expect(state.deleted).toEqual([value.meta.id])
 expect(state.errors).toEqual([])
})
test("viewers can download saved packages but cannot create or delete them",async({page})=>{
 const value=savedPackage()
 const state=await setup(page,{role:"viewer",packages:[value]})
 await bar(page).getByRole("button",{name:"Packages",exact:true}).click()
 const dialog=page.getByRole("dialog",{name:"Saved packages"})
 await expect(dialog.getByRole("button",{name:"Create from saved revision 1",exact:true})).toBeDisabled()
 await expect(dialog.getByRole("button",{name:"Delete package "+value.meta.id})).toBeDisabled()
 const event=page.waitForEvent("download")
 await dialog.getByRole("button",{name:"Download package "+value.meta.id}).click()
 expect((await event).suggestedFilename()).toBe(value.meta.id+".tar")
 expect(state.created).toEqual([]);expect(state.deleted).toEqual([]);expect(state.errors).toEqual([])
})
test("corruption and storage errors do not replace a draft or remove a package",async({page})=>{
 const value=savedPackage()
 const state=await setup(page,{packages:[value]})
 state.corrupt=true
 await bar(page).getByRole("button",{name:"Packages",exact:true}).click()
 const dialog=page.getByRole("dialog",{name:"Saved packages"})
 await dialog.getByRole("button",{name:"Download package "+value.meta.id}).click()
 await expect(dialog.getByRole("alert")).toContainText("checksum mismatch")
 state.failDelete=true
 await dialog.getByRole("button",{name:"Delete package "+value.meta.id}).click()
 const confirmation=page.getByRole("dialog",{name:"Delete saved package?"})
 await confirmation.getByRole("button",{name:"Delete package",exact:true}).click()
 await expect(confirmation.getByRole("alert")).toContainText(requestId)
 await confirmation.getByRole("button",{name:"Cancel",exact:true}).click()
 state.failCreate=true
 await dialog.getByRole("button",{name:"Create from saved revision 1",exact:true}).click()
 await expect(dialog.getByRole("alert")).toContainText(requestId)
 expect(state.items.size).toBe(1)
 await dialog.getByRole("button",{name:"Close dialog",exact:true}).click()
 await page.getByRole("textbox",{name:"Project name"}).fill("Keep my local draft")
 await bar(page).getByRole("button",{name:"Packages",exact:true}).click()
 await expect(dialog.getByRole("button",{name:"Create from saved revision 1",exact:true})).toBeDisabled()
 await dialog.getByRole("button",{name:"Close dialog",exact:true}).click()
 await expect(page.getByRole("textbox",{name:"Project name"})).toHaveValue("Keep my local draft")
 expect(state.errors).toEqual([])
})
