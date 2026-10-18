import {createRequire} from "node:module"
import {randomBytes,randomUUID,createHash} from "node:crypto"
import {readFile,writeFile} from "node:fs/promises"
import path from "node:path"

const require=createRequire(new URL("../frontend/package.json",import.meta.url))
const {chromium,expect}=require("@playwright/test")
const pathname=response=>new URL(response.url()).pathname
const capture=(page,method,url)=>page.waitForResponse(response=>response.request().method()===method&&pathname(response)===url)
const hash=body=>createHash("sha256").update(body).digest("hex")
function ensure(value,message){if(!value)throw new Error(message)}

export async function checkBrowser({baseURL,compose,report}){
 const email="smoke-"+randomUUID()+"@example.test"
 const otherEmail="smoke-"+randomUUID()+"@example.test"
 const password=randomBytes(24).toString("base64url")+"-aA1!"
 for(const account of [email,otherEmail]){
  const response=await fetch(baseURL+"/api/v1/auth/register",{method:"POST",headers:{"Content-Type":"application/json",Origin:baseURL},body:JSON.stringify({email:account,password}),signal:AbortSignal.timeout(30000)})
  ensure(response.status===201,"Smoke registration failed (HTTP "+response.status+")")
 }
 const promoted=await compose("exec","-T","postgres","psql","-v","ON_ERROR_STOP=1","-U","helmsman","-d","helmsman","-tAc",
  "UPDATE users SET role='editor' WHERE email='"+email+"' RETURNING id")
 ensure(promoted.stdout.split(/\r?\n/).filter(line=>/^[a-f0-9-]{36}$/.test(line.trim())).length===1,"Smoke editor was not created")
 const browser=await chromium.launch({headless:true,...(process.env.PLAYWRIGHT_CHANNEL?{channel:process.env.PLAYWRIGHT_CHANNEL}:{})})
 // Pace the test's own requests within the unchanged default IP/RPC budgets.
 // Responses always come from the actual stack; there are no API fixtures.
 let previous=Promise.resolve()
 const pace=()=>{previous=previous.then(()=>new Promise(resolve=>setTimeout(resolve,1000)));return previous}
 const context=await browser.newContext({viewport:{width:1440,height:900},acceptDownloads:true})
 await context.route("**/api/v1/**",async route=>{await pace();await route.continue()})
 const page=await context.newPage()
 page.setDefaultTimeout(20000)
 let phase="browser login"
 const errors=[]
 page.on("pageerror",()=>errors.push("pageerror"))
 try{
  await page.goto(baseURL)
  await page.getByLabel("Email",{exact:true}).fill(email)
  await page.getByLabel("Password",{exact:true}).fill(password)
  await page.getByRole("button",{name:"Enter designer",exact:true}).click()
  const workspace=page.getByRole("region",{name:"Project workspace"})
  await expect(workspace).toBeVisible()
  ensure((await context.cookies()).some(cookie=>cookie.httpOnly),"A browser HttpOnly cookie is required")
  ensure(await page.evaluate(()=>!Object.values(localStorage).some(value=>/^eyJ[A-Za-z0-9_-]+\./.test(value))),"A JWT was stored in localStorage")

  phase="project creation and persistence"
  const projectName="Smoke "+randomUUID()
  await page.getByRole("textbox",{name:"Project name"}).fill(projectName)
  await page.getByRole("textbox",{name:"Project description"}).fill("Original smoke description")
  const createdResponse=capture(page,"POST","/api/v1/projects")
  await workspace.getByRole("button",{name:"Create project",exact:true}).click()
  const created=await createdResponse
  ensure(created.status()===201,"Project creation failed")
  const project=await created.json()
  ensure(project.revision===1,"A new project must start at revision 1")
  await expect(workspace.getByRole("status")).toHaveText("Project saved.")
  await page.getByRole("textbox",{name:"Project description"}).fill("Persisted smoke description")
  const savedResponse=capture(page,"PUT","/api/v1/projects/"+project.id)
  await workspace.getByRole("button",{name:"Save project",exact:true}).click()
  const saved=await savedResponse
  ensure(saved.status()===200&&(await saved.json()).revision===2,"A saved edit must advance the revision")
  await expect(workspace.getByRole("status")).toHaveText("Project saved.")
  await page.reload()
  await expect(page.getByRole("textbox",{name:"Project name"})).toHaveValue(projectName)
  await expect(page.getByRole("textbox",{name:"Project description"})).toHaveValue("Persisted smoke description")

  phase="project history"
  await workspace.getByRole("button",{name:"History",exact:true}).click()
  const history=page.getByRole("dialog",{name:"Project history"})
  await history.getByRole("button",{name:"View revision 1",exact:true}).click()
  await expect(history.getByRole("region",{name:"Revision preview"})).toContainText("Original smoke description")
  await history.getByRole("button",{name:"Close dialog",exact:true}).click()

  phase="saved package generation and download"
  await workspace.getByRole("button",{name:"Packages",exact:true}).click()
  const packages=page.getByRole("dialog",{name:"Saved packages"})
  const bundleResponse=capture(page,"POST","/api/v1/projects/"+project.id+"/bundles")
  await packages.getByRole("button",{name:"Create from saved revision 2",exact:true}).click()
  const stored=await bundleResponse
  ensure(stored.status()===201,"Package generation failed")
  const bundle=await stored.json()
  ensure(bundle.project_id===project.id&&bundle.revision===2,"Package provenance differs from the saved project")
  const download=page.waitForEvent("download")
  await packages.getByRole("button",{name:"Download package "+bundle.id}).click()
  const archive=await readFile(await (await download).path())
  ensure(archive.length===bundle.size&&hash(archive)===bundle.sha256,"Downloaded archive integrity mismatch")
  await packages.getByRole("button",{name:"Close dialog",exact:true}).click()

  phase="simulation and persisted SSE events"
  const jobResponse=capture(page,"POST","/api/v1/jobs")
  await page.getByRole("button",{name:"Simulate saved graph",exact:true}).click()
  const accepted=await jobResponse
  ensure(accepted.status()===202,"Simulation was not accepted")
  const job=await accepted.json()
  ensure(job.graph_revision===2&&job.project_id===project.id,"Job revision mismatch")
  const runs=page.getByRole("dialog",{name:"Run history"})
  await expect(runs.getByText("simulation · plan · succeeded · plan_verified",{exact:true})).toBeVisible({timeout:60000})
  await expect(runs.getByLabel("Run events")).not.toBeEmpty()
  const logDownload=page.waitForEvent("download")
  await runs.getByRole("button",{name:"Download logs",exact:true}).click()
  const logText=await readFile(await (await logDownload).path(),"utf8")
  const events=logText.trim().split("\n").map(line=>JSON.parse(line))
  ensure(events.length>0&&events.every((event,index)=>Number.isSafeInteger(event.sequence)&&event.sequence>0&&(index===0||event.sequence>events[index-1].sequence)),"Persisted log sequence is invalid")
  await runs.getByRole("button",{name:"Close dialog",exact:true}).click()

  phase="CSRF protection and foreign project isolation"
  await pace()
  const forbidden=await context.request.put(baseURL+"/api/v1/projects/"+project.id,{headers:{Origin:baseURL},data:{description:"must not change",expected_revision:2}})
  ensure(forbidden.status()===403,"Missing CSRF was accepted")
  const foreign=await browser.newContext()
  await pace()
  const login=await foreign.request.post(baseURL+"/api/v1/auth/session",{headers:{Origin:baseURL,"X-Helmsman-CSRF":"login"},data:{email:otherEmail,password}})
  ensure(login.status()===200,"Second browser login failed")
  for(const url of ["/api/v1/projects/"+project.id,"/api/v1/projects/"+project.id+"/revisions","/api/v1/project-bundles/"+bundle.id+"/download"]){
   await pace()
   const denied=await foreign.request.get(baseURL+url)
   ensure(denied.status()===404,"A foreign project resource was exposed")
  }
  await foreign.close()

  phase="package persistence after reload"
  await page.reload()
  await expect(page.getByRole("textbox",{name:"Project description"})).toHaveValue("Persisted smoke description")
  await workspace.getByRole("button",{name:"Packages",exact:true}).click()
  const secondDownload=page.waitForEvent("download")
  await packages.getByRole("button",{name:"Download package "+bundle.id}).click()
  ensure(hash(await readFile(await (await secondDownload).path()))===bundle.sha256,"Stored archive changed after reload")
  await packages.getByRole("button",{name:"Close dialog",exact:true}).click()

  phase="project deletion and job retention"
  await workspace.getByRole("button",{name:"Delete current project",exact:true}).click()
  const deletion=capture(page,"DELETE","/api/v1/projects/"+project.id)
  await page.getByRole("dialog",{name:"Delete project?"}).getByRole("button",{name:"Delete project",exact:true}).click()
  ensure((await deletion).status()===204,"Project deletion failed")
  await expect(workspace.getByRole("status")).toHaveText("Project deleted.")
  await pace()
  ensure((await context.request.get(baseURL+"/api/v1/jobs/"+job.id)).status()===200,"Deleting a project lost its job history")
  await pace()
  ensure((await context.request.get(baseURL+"/api/v1/project-bundles/"+bundle.id)).status()===404,"Deleting a project retained a package")

  phase="server logout and copied-cookie revocation"
  const copied=await browser.newContext({storageState:await context.storageState()})
  await page.getByRole("button",{name:"Sign out",exact:true}).click()
  await expect(page.getByRole("button",{name:"Enter designer",exact:true})).toBeVisible()
  await pace()
  ensure((await copied.request.get(baseURL+"/api/v1/auth/session")).status()===401,"A copied cookie survived server logout")
  await copied.close()
  ensure(errors.length===0,"The browser reported an application error")
  await writeFile(path.join(report,"result.json"),JSON.stringify({passed:true,checks:["browser cookie","project CRUD","history","packages","simulation","SSE logs","CSRF","foreign access","logout revocation"]},null,2))
 }catch{
  try{await page.screenshot({path:path.join(report,"failure.png"),fullPage:true,mask:[page.locator('input[type="password"]')]})}catch{/* Keep the original phase when a browser has disconnected. */}
  throw new Error("Real stack smoke failed at: "+phase)
 }finally{await context.close();await browser.close()}
}
