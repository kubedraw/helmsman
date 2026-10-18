import {test,expect} from "@playwright/test"
import {mockBrowserSession} from "./session-fixture.mjs"
import {analysisResponse} from "./analysis-fixture.mjs"
import {readFileSync} from "node:fs"

const catalog=JSON.parse(readFileSync(new URL("../../backend/shared/catalog/catalog.json",import.meta.url),"utf8"))
const id="28d7b9dc-e2a0-4f83-9cdb-16b34d75aabb"
const user="2b0abc58-1df2-4f5e-9f11-9a529ef2c023"
const node=(id,type="worker",cpu="4")=>({id,type,name:id,label:id,position:{x:50,y:50},properties:{cpu}})
async function setup(page,role="editor"){
 const old={project_id:id,revision:1,name:"Old name",description:"Old description",status:"draft",created_at:new Date().toISOString(),
  topology:{nodes:[node("worker"),node("removed")],edges:[{id:"old-link",source:"worker",target:"removed"}]}}
 const project={id,user_id:user,revision:2,name:"Current name",description:"Current description",status:"draft",
  created_at:old.created_at,updated_at:old.created_at,topology:{nodes:[node("worker","worker","8"),node("added","control-plane")],
   edges:[{id:"new-link",source:"added",target:"worker"}]}}
 project.topology.nodes[0].position={x:200,y:100}
 const writes=[],errors=[]
 const session=mockBrowserSession(role)
 await page.addInitScript(({id,user})=>localStorage.setItem("helmsman:active-project:"+user,id),{id,user})
 page.on("pageerror",error=>errors.push(error.message))
 await page.route("**/api/v1/**",async route=>{
  if(await session(route))return
  const request=route.request(),path=new URL(request.url()).pathname
  if(request.method()!=="GET"&&path!=="/api/v1/analyze")writes.push(path)
  const json=body=>route.fulfill({status:200,contentType:"application/json",body:JSON.stringify(body)})
  if(path==="/api/v1/catalog")return json(catalog)
  if(path==="/api/v1/analyze")return json(analysisResponse(request.postDataJSON().topology))
  if(path==="/api/v1/execution/capabilities")return json({enabled:false})
  if(path==="/api/v1/projects/"+id)return json(project)
  if(path==="/api/v1/projects/"+id+"/revisions")return json({items:[{project_id:id,revision:1,name:old.name,status:"draft",created_at:old.created_at}]})
  if(path==="/api/v1/projects/"+id+"/revisions/1")return json(old)
  throw new Error("Unexpected comparison request "+path)
 })
 await page.goto("/")
 await expect(page.getByRole("textbox",{name:"Project name"})).toHaveValue("Current name")
 return {writes,errors}
}
test("revision comparison includes local edits and graph changes without saving or replacing the draft",async({page})=>{
 const state=await setup(page)
 await page.getByRole("textbox",{name:"Project name"}).fill("Unsaved comparison")
 await page.getByRole("button",{name:"History",exact:true}).click()
 const dialog=page.getByRole("dialog",{name:"Project history"})
 await dialog.getByRole("button",{name:"View revision 1",exact:true}).click()
 const comparison=page.getByRole("region",{name:"Revision comparison"})
 await expect(comparison).toContainText("based on revision 2")
 await expect(comparison.getByRole("region",{name:"Metadata changes"})).toContainText("Unsaved comparison")
 await expect(comparison.getByRole("region",{name:"Node changes"})).toContainText("Added: added")
 await expect(comparison).toContainText("Removed: removed")
 const changedWorker=comparison.locator("details").filter({hasText:"Changed: worker · worker"})
 await changedWorker.locator("summary").click()
 await expect(comparison).toContainText("Setting: cpu")
 await expect(comparison).toContainText("Before: 4")
 await expect(comparison).toContainText("After: 8")
 await expect(comparison.getByRole("region",{name:"Link changes"})).toContainText("old-link")
 await expect(comparison.getByText("Position",{exact:true})).toHaveCount(0)
 await comparison.getByLabel("Include layout changes").check()
 await expect(changedWorker.getByText("Position",{exact:true})).toBeVisible()
 await dialog.getByRole("button",{name:"Close dialog",exact:true}).click()
 await expect(page.getByRole("textbox",{name:"Project name"})).toHaveValue("Unsaved comparison")
 await expect(page.getByRole("region",{name:"Project workspace"}).getByRole("status")).toHaveText("Unsaved changes")
 await expect(page.locator(".react-flow__node")).toHaveCount(2)
 expect(state.writes).toEqual([])
 expect(state.errors).toEqual([])
})
test("a viewer can compare history while restore and editing remain disabled",async({page})=>{
 const state=await setup(page,"viewer")
 await page.getByRole("button",{name:"History",exact:true}).click()
 const dialog=page.getByRole("dialog",{name:"Project history"})
 await dialog.getByRole("button",{name:"View revision 1",exact:true}).click()
 await expect(page.getByRole("region",{name:"Revision comparison"})).toContainText("Changes from revision 1")
 await expect(dialog.getByRole("button",{name:"Restore revision",exact:true})).toBeDisabled()
 await dialog.getByRole("button",{name:"Close dialog",exact:true}).click()
 await expect(page.getByRole("textbox",{name:"Project name"})).toBeDisabled()
 expect(state.writes).toEqual([])
 expect(state.errors).toEqual([])
})
