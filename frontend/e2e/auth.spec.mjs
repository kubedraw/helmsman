import { test, expect } from "@playwright/test"
import { readFileSync } from "node:fs"
import { analysisResponse } from "./analysis-fixture.mjs"
const catalog = JSON.parse(readFileSync(new URL("../../backend/shared/catalog/catalog.json",import.meta.url),"utf8"))

test("HttpOnly sign-in restores on reload; failed logout stays signed in; successful logout reaches other tabs",async({page,context})=>{
 let active=false,failLogout=false
 const profile={user:{id:"2b0abc58-1df2-4f5e-9f11-9a529ef2c023",email:"browser@example.com",role:"editor",expires_at:new Date(Date.now()+3600000).toISOString()},csrf_token:"c".repeat(43)}
 await context.addInitScript(()=>localStorage.setItem("helmsman_token","obsolete-credential"))
 await context.route("**/api/v1/**",async(route)=>{
  const req=route.request(),url=new URL(req.url()),path=url.pathname
  const json=(body,status=200,headers={})=>route.fulfill({status,contentType:"application/json",headers,body:JSON.stringify(body)})
  expect(req.headers().authorization).toBeUndefined()
  if(path==="/api/v1/auth/providers")return json({oidc:false})
  if(path==="/api/v1/auth/session"){
   if(req.method()==="POST"){
    expect(req.headers()["x-helmsman-csrf"]).toBe("login")
    expect(req.headers().origin).toBe(url.origin)
    active=true
    return json(profile,200,{"Set-Cookie":"helmsman_session=browser-fixture; Path=/; HttpOnly; SameSite=Lax","Cache-Control":"no-store"})
   }
   if(req.method()==="DELETE"){
    expect(req.headers()["x-helmsman-csrf"]).toBe(profile.csrf_token)
    expect(req.headers().origin).toBe(url.origin)
    if(failLogout)return json({error:{code:"internal_error",message:"Logout temporarily unavailable"}},503)
    active=false
    return route.fulfill({status:204,headers:{"Set-Cookie":"helmsman_session=; Path=/; HttpOnly; SameSite=Lax; Max-Age=0"}})
   }
   if(!active||!req.headers().cookie?.includes("helmsman_session=browser-fixture"))return json({error:{code:"unauthorized",message:"No session"}},401)
   return json(profile)
  }
  if(req.method()!=="GET")expect(req.headers()["x-helmsman-csrf"]).toBe(profile.csrf_token)
  if(path==="/api/v1/catalog")return json(catalog)
  if(path==="/api/v1/execution/capabilities")return json({enabled:false})
  if(path==="/api/v1/projects")return json([])
  if(path==="/api/v1/analyze")return json(analysisResponse(req.postDataJSON().topology))
  throw new Error("Unexpected browser request: "+path)
 })
 await page.goto("/")
 await page.getByLabel("Email",{exact:true}).fill("browser@example.com")
 await page.getByLabel("Password",{exact:true}).fill("browser-password")
 await page.getByRole("button",{name:"Enter designer"}).click()
 await expect(page.getByRole("region",{name:"Project workspace"})).toBeVisible()
 expect(await page.evaluate(()=>localStorage.getItem("helmsman_token"))).toBeNull()
 expect(await page.evaluate(()=>document.cookie)).not.toContain("helmsman_session")
 expect((await context.cookies()).find(cookie=>cookie.name==="helmsman_session").httpOnly).toBe(true)
 await page.reload()
 await expect(page.getByRole("region",{name:"Project workspace"})).toBeVisible()
 const other=await context.newPage()
 await other.goto("/")
 await expect(other.getByRole("region",{name:"Project workspace"})).toBeVisible()
 async function signOut(){
  await page.getByRole("button",{name:"Sign out",exact:true}).click()
  const discard=page.getByRole("button",{name:"Discard and continue"})
  if(await discard.isVisible())await discard.click()
 }
 failLogout=true
 await signOut()
 await expect(page.getByRole("alert").filter({hasText:"Logout temporarily unavailable"})).toBeVisible()
 await expect(page.getByRole("region",{name:"Project workspace"})).toBeVisible()
 expect((await context.cookies()).some(cookie=>cookie.name==="helmsman_session")).toBe(true)
 failLogout=false
 await signOut()
 await expect(page.getByRole("button",{name:"Enter designer"})).toBeVisible()
 await expect(other.getByRole("button",{name:"Enter designer"})).toBeVisible()
 expect((await context.cookies()).some(cookie=>cookie.name==="helmsman_session")).toBe(false)
 await other.close()
})
