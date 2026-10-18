import test from "node:test"
import assert from "node:assert/strict"
import {mkdtemp,readFile,readdir,rm,stat,copyFile} from "node:fs/promises"
import {spawnSync} from "node:child_process"
import {tmpdir} from "node:os"
import path from "node:path"
import {runStackSmoke} from "./stack-smoke.mjs"

async function fixture(t){
 const root=await mkdtemp(path.join(tmpdir(),"helmsman-smoke-test-"))
 t.after(()=>rm(root,{recursive:true,force:true}))
 return root
}
test("a real check uses its own project, ports, secrets and volumes and cleans only that project",async t=>{
 const directory=await fixture(t),commands=[]
 let secretFile
 const result=await runStackSmoke({directory,onProgress:()=>{},execute:async(args,options)=>{
  commands.push(args)
  assert.equal(options.cwd,directory)
  const project=args[args.indexOf("-p")+1]
  assert.match(project,/^helmsman-smoke-[a-f0-9]{32}$/)
  assert.notEqual(options.env.FRONTEND_PORT,options.env.API_PORT)
  assert.equal(options.env.BROWSER_ORIGIN,"http://127.0.0.1:"+options.env.FRONTEND_PORT)
  const override=JSON.parse(await readFile(args[args.lastIndexOf("-f")+1],"utf8"))
  secretFile=override.secrets.jwt_secret.file
  const directoryMode=(await stat(path.dirname(secretFile))).mode&0o777
  if(process.platform!=="win32")assert.equal(directoryMode,0o700)
  assert.equal((await readFile(secretFile,"utf8")).trim().length,64)
  assert.notEqual(await readFile(secretFile,"utf8"),await readFile(override.secrets.db_password.file,"utf8"))
  return {code:0,stdout:"",stderr:""}
 },check:async({baseURL})=>{assert.match(baseURL,/^http:\/\/127\.0\.0\.1:\d+$/)}})
 assert.equal(commands.length,3)
 assert.ok(commands[0].includes("up"))
 assert.ok(commands[1].includes("logs"))
 const down=commands[2].slice(commands[2].indexOf("down"))
 assert.deepEqual(down,["down","--volumes","--remove-orphans","--timeout","15"])
 await assert.rejects(stat(secretFile),{code:"ENOENT"})
 assert.deepEqual((await readdir(path.join(directory,"tmp"))).filter(name=>name.startsWith("stack-smoke-")&&name!=="stack-smoke-reports"),[])
 assert.equal(path.basename(result.report),result.project.slice("helmsman-smoke-".length))
})
test("failed startup still removes its containers and temporary credentials",async t=>{
 const directory=await fixture(t),commands=[]
 const failure=new Error("startup failed")
 await assert.rejects(runStackSmoke({directory,onProgress:()=>{},execute:async args=>{
  commands.push(args)
  if(args.includes("up"))throw failure
  return {code:0,stdout:"",stderr:""}
 },check:async()=>assert.fail("browser must not run after failed startup")}),error=>error===failure)
 assert.ok(commands.at(-1).includes("down"))
 assert.deepEqual((await readdir(path.join(directory,"tmp"))).filter(name=>name!=="stack-smoke-reports"),[])
})
test("a failed check cannot hide a cleanup failure; log failures do not prevent cleanup",async t=>{
 const directory=await fixture(t),commands=[]
 const checkFailure=new Error("check failed"),cleanupFailure=new Error("cleanup failed")
 await assert.rejects(runStackSmoke({directory,onProgress:()=>{},execute:async args=>{
  commands.push(args)
  if(args.includes("logs"))throw new Error("logs unavailable")
  if(args.includes("down"))throw cleanupFailure
  return {code:0,stdout:"",stderr:""}
 },check:async()=>{throw checkFailure}}),error=>error instanceof AggregateError&&error.errors[0]===checkFailure&&error.errors[1]===cleanupFailure)
 assert.ok(commands.at(-1).includes("down"))
 assert.deepEqual((await readdir(path.join(directory,"tmp"))).filter(name=>name!=="stack-smoke-reports"),[])
})

test("Linux Compose secrets retain their contents and are readable by nonroot mounts", {skip:process.platform==="win32"},async t=>{
 const directory=await fixture(t)
 const script=path.join(directory,"init-secrets.sh")
 await copyFile(new URL("../deployments/docker-compose/init-secrets.sh",import.meta.url),script)
 const run=()=>spawnSync("bash",[script],{encoding:"utf8"})
 assert.equal(run().status,0)
 const secret=path.join(directory,"secrets","jwt_secret")
 const first=await readFile(secret)
 assert.equal((await stat(path.dirname(secret))).mode&0o777,0o700)
 assert.equal((await stat(secret)).mode&0o777,0o444)
 assert.equal(first.toString().trim().length,64)
 assert.equal(run().status,0)
 assert.equal(first.equals(await readFile(secret)),true)
})
