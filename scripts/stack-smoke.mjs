import {spawn} from "node:child_process"
import {randomBytes,randomUUID} from "node:crypto"
import {mkdir,mkdtemp,writeFile,chmod,realpath,rm} from "node:fs/promises"
import net from "node:net"
import path from "node:path"
import {fileURLToPath} from "node:url"

const root=path.resolve(path.dirname(fileURLToPath(import.meta.url)),"..")
export async function allocatePorts(){
 const servers=[]
 try{
  for(let index=0;index<2;index++){
   const server=net.createServer();servers.push(server)
   await new Promise((resolve,reject)=>{server.once("error",reject);server.listen(0,"127.0.0.1",resolve)})
  }
  return servers.map(server=>server.address().port)
 }finally{await Promise.all(servers.map(server=>new Promise(resolve=>server.close(resolve))))}
}
export function docker(args,options={}){
 return new Promise((resolve,reject)=>{
  const child=spawn("docker",args,{...options,stdio:["pipe","pipe","pipe"],windowsHide:true})
  const output=[],errors=[]
  child.stdout.on("data",value=>{output.push(value);options.progress?.(value)})
  child.stderr.on("data",value=>{errors.push(value);options.progress?.(value)})
  if(options.input)child.stdin.write(options.input)
  child.stdin.end()
  const timeout=setTimeout(()=>child.kill(),20*60*1000)
  child.once("error",error=>{clearTimeout(timeout);reject(error)})
  child.once("close",code=>{
   clearTimeout(timeout)
   const result={code,stdout:Buffer.concat(output).toString(),stderr:Buffer.concat(errors).toString()}
   if(code!==0){const error=new Error("Docker command failed (exit "+code+"). See the isolated smoke report.");error.result=result;reject(error)}
   else resolve(result)
  })
 })
}
export async function runStackSmoke({directory=root,execute=docker,check,onProgress=console.log}={}){
 if(!check)throw new Error("A smoke check is required")
 const tmp=path.join(directory,"tmp")
 await mkdir(tmp,{recursive:true})
 const temporary=await mkdtemp(path.join(tmp,"stack-smoke-"))
 const runId=randomUUID().replaceAll("-","")
 const project="helmsman-smoke-"+runId
 const report=path.join(tmp,"stack-smoke-reports",runId)
 await mkdir(report,{recursive:true})
 let started=false,failed,cleanupFailure
 const [frontendPort,apiPort]=await allocatePorts()
 const baseURL="http://127.0.0.1:"+frontendPort
 const env={...process.env,FRONTEND_PORT:String(frontendPort),API_PORT:String(apiPort),BROWSER_ORIGIN:baseURL,COMPOSE_PARALLEL_LIMIT:"2"}
 const args=["compose","--env-file",path.join(temporary,"empty.env"),"-p",project,"-f",path.join(directory,"deployments/docker-compose/docker-compose.yml"),"-f",path.join(temporary,"override.json")]
 const compose=(...command)=>execute([...args,...command],{cwd:directory,env,...(command[0]==="up"?{progress:value=>onProgress(value.toString())}:{})})
 try{
  await chmod(temporary,0o700)
  await writeFile(path.join(temporary,"empty.env"),"")
  for(const name of ["jwt_secret","db_password"]){
   // The private host directory protects files; mounted files must be readable by uid 65532.
   await writeFile(path.join(temporary,name),randomBytes(32).toString("hex")+"\n",{mode:0o444})
  }
  const secrets=Object.fromEntries(["jwt_secret","db_password"].map(name=>[name,{file:path.join(temporary,name)}]))
  await writeFile(path.join(temporary,"override.json"),JSON.stringify({secrets}))
  onProgress("Starting isolated stack "+project)
  onProgress("Report: "+path.relative(directory,report))
  started=true
  const up=await compose("up","--build","-d","--wait","--wait-timeout","180")
  await writeFile(path.join(report,"compose.log"),up.stdout+up.stderr)
  await check({baseURL,compose,directory,report})
  onProgress("Real stack smoke checks passed")
 }catch(error){
  failed=error
  if(error.result)await writeFile(path.join(report,"compose.log"),error.result.stdout+error.result.stderr)
 }finally{
  if(started){
   try{
    const logs=await compose("logs","--no-color","--tail","100")
    await writeFile(path.join(report,"services.log"),logs.stdout+logs.stderr)
   }catch{ /* Cleanup must still run if log collection fails. */ }
   try{await compose("down","--volumes","--remove-orphans","--timeout","15")}
   catch(error){cleanupFailure=error}
  }
  // Only remove the exact temporary directory created here, under this checkout's tmp.
  const actual=await realpath(temporary), parent=await realpath(tmp)
  if(path.dirname(actual)!==parent||!path.basename(actual).startsWith("stack-smoke-"))throw new Error("Unexpected smoke directory; refusing cleanup")
  for(const name of ["jwt_secret","db_password"]){
   try{await chmod(path.join(temporary,name),0o600)}catch(error){if(error.code!=="ENOENT")throw error}
  }
  await rm(actual,{recursive:true,force:true})
 }
 if(failed&&cleanupFailure)throw new AggregateError([failed,cleanupFailure],"Smoke checks and isolated container cleanup failed")
 if(failed)throw failed
 if(cleanupFailure)throw cleanupFailure
 return {project,report}
}
if(process.argv[1]&&path.resolve(process.argv[1])===fileURLToPath(import.meta.url)){
 try{
  const {checkBrowser}=await import("./stack-smoke-browser.mjs")
  const result=await runStackSmoke({check:checkBrowser})
  console.log("Report: "+path.relative(root,result.report))
 }catch(error){console.error(error.message);process.exitCode=1}
}
