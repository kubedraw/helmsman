import {spawn,execFileSync} from "node:child_process"
import {randomUUID,randomBytes} from "node:crypto"
import {mkdir,mkdtemp,writeFile,realpath,rm,chmod} from "node:fs/promises"
import path from "node:path"
import {fileURLToPath} from "node:url"
import {waitForPostgres} from "./database-recovery-support.mjs"
import {testPostgresImage,validatePostgresServerVersion} from "./postgres-version.mjs"

const root=path.resolve(path.dirname(fileURLToPath(import.meta.url)),"..")
const id=randomUUID().replaceAll("-","")
const prefix="helmsman-oidc-"+id
const label="helmsman.test.run="+id
const controller=new AbortController()
const stop=()=>controller.abort()
process.once("SIGINT",stop);process.once("SIGTERM",stop)
const resources=[]
let networkCreated=false,temporary
async function command(args,{input,allowFailure=false,stream=false,signal=controller.signal}={}){
 return new Promise((resolve,reject)=>{
  const child=spawn("docker",args,{stdio:["pipe","pipe","pipe"],windowsHide:true,...(signal===false?{}:{signal})})
  const stdout=[],stderr=[]
  child.stdout.on("data",value=>{stdout.push(value);if(stream)process.stdout.write(value)})
  child.stderr.on("data",value=>{stderr.push(value);if(stream)process.stderr.write(value)})
  child.stdin.on("error",()=>{})
  child.stdin.end(input)
  child.once("error",reject)
  child.once("close",code=>{
   const result={code,stdout:Buffer.concat(stdout).toString(),stderr:Buffer.concat(stderr).toString()}
   if(code!==0&&!allowFailure)reject(new Error("Identity-provider test Docker command failed; stage diagnostics are in the lab report"))
   else resolve(result)
  })
 })
}
const goImage=process.env.HELMSMAN_KEYCLOAK_GO_IMAGE||"golang:1.27.5"
const tmp=path.join(root,"tmp"),report=path.join(tmp,"keycloak-reports",id)
const mount=(source,target,readonly=false)=>["--mount","type=bind,source="+source+",target="+target+(readonly?",readonly":"")]
async function runOwned(name,args){
 resources.push(name)
 return command(["run","-d","--name",name,"--label",label,"--network",prefix,...args])
}
try{
 await mkdir(tmp,{recursive:true})
 temporary=await mkdtemp(path.join(tmp,"keycloak-"))
 await chmod(temporary,0o700)
 await mkdir(report,{recursive:true,mode:0o700})
 console.log("Disposable identity-provider lab: "+prefix)
 console.log("Report: "+path.relative(root,report))
 await command(["network","create","--label",label,prefix])
 networkCreated=true
 const clientSecret=randomBytes(32).toString("hex"),userPassword=randomBytes(32).toString("hex")
 const realm={realm:"helmsman-test",enabled:true,sslRequired:"none",registrationAllowed:false,
 clients:[{clientId:"helmsman-test",enabled:true,protocol:"openid-connect",publicClient:false,secret:clientSecret,
 standardFlowEnabled:true,directAccessGrantsEnabled:false,serviceAccountsEnabled:false,
 redirectUris:["http://127.0.0.1:18981/api/v1/auth/oidc/callback"],
 webOrigins:["http://127.0.0.1:18981"],attributes:{"pkce.code.challenge.method":"S256"}}],
 users:[{username:"helmsman-test",enabled:true,emailVerified:true,email:"keycloak-user@example.test",
 firstName:"Disposable",lastName:"Fixture",credentials:[{type:"password",value:userPassword,temporary:false}]}]}
 await writeFile(path.join(temporary,"realm.json"),JSON.stringify(realm),{mode:0o444})
 const keycloak=prefix+"-keycloak"
 await runOwned(keycloak,["--memory=1g","--cpus=2","--cap-drop=ALL","--security-opt=no-new-privileges:true",
 "-e","KC_HOSTNAME=http://127.0.0.1:8080",...mount(path.join(temporary,"realm.json"),"/opt/keycloak/data/import/realm.json",true),
 "quay.io/keycloak/keycloak:26.8.0","start-dev","--import-realm"])
 const db=prefix+"-db"
 const password=randomBytes(32).toString("hex")
 await writeFile(path.join(temporary,"db_password"),password+"\n",{mode:0o444})
 await runOwned(db,["-e","POSTGRES_USER=helmsman_test","-e","POSTGRES_DB=helmsman_test","-e","POSTGRES_PASSWORD_FILE=/run/secrets/db_password",
  ...mount(path.join(temporary,"db_password"),"/run/secrets/db_password",true),testPostgresImage])
 await waitForPostgres(command,db,{databaseName:"helmsman_test",signal:controller.signal})
 const serverVersion=await command(["exec",db,"psql","-X","-v","ON_ERROR_STOP=1","-U","helmsman_test","-d","helmsman_test","-Atc","SHOW server_version_num"])
 const serverVersionNum=validatePostgresServerVersion(serverVersion.stdout)
 const filenames=execFileSync("git",["ls-files","-z","--cached","--others","--exclude-standard"],{cwd:root})
 const names=[...new Set(filenames.toString().split("\0").filter(Boolean))]
 for(const name of names){
  const actual=await realpath(path.join(root,name))
  if(!actual.startsWith(root+path.sep))throw new Error("Source snapshot escapes the checkout")
 }
 const list=path.join(temporary,"source-files")
 await writeFile(list,names.join("\0")+"\0")
 execFileSync("tar",["-cf",path.relative(root,path.join(temporary,"source.tar")),"--null","-T",path.relative(root,list)],{cwd:root})
 await writeFile(path.join(temporary,"go.env"),"HELMSMAN_TEST_DATABASE_URL=postgres://helmsman_test:"+password+"@"+db+":5432/helmsman_test?sslmode=disable\nHELMSMAN_TEST_OIDC_ISSUER=http://127.0.0.1:8080/realms/helmsman-test\nHELMSMAN_TEST_OIDC_CLIENT_SECRET="+clientSecret+"\nHELMSMAN_TEST_OIDC_USERNAME=helmsman-test\nHELMSMAN_TEST_OIDC_PASSWORD="+userPassword+"\nGOTOOLCHAIN=go1.27.5\n",{mode:0o600})
 const runner=prefix+"-runner"
 resources.push(runner)
 console.log("Starting real Authorization Code + PKCE against disposable Keycloak")
 const result=await command(["run","--rm","--name",runner,"--label",label,"--network","container:"+keycloak,"--env-file",path.join(temporary,"go.env"),
  ...mount(temporary,"/input",true),...mount(report,"/reports"),
  "--mount","type=volume,source=helmsman-test-gocache,target=/root/.cache/go-build",
  "--mount","type=volume,source=helmsman-test-modcache,target=/go/pkg/mod",goImage,"bash","-ec",
  "mkdir -p /workspace; tar -xf /input/source.tar -C /workspace; cd /workspace/backend/auth; go test -race -count=1 -timeout=6m -run '^TestKeycloakAuthorizationCodeAcrossAuthReplicas$' -v ./handler"],{stream:true,allowFailure:true})
 await writeFile(path.join(report,"test.log"),result.stdout+result.stderr)
 await writeFile(path.join(report,"result.json"),JSON.stringify({provider:"Keycloak 26.8.0",protocol:"Authorization Code + PKCE S256",serverVersionNum,passed:result.code===0,exitCode:result.code},null,2)+"\n")
 if(result.code!==0)throw new Error("Real Keycloak protocol verification failed; inspect the local test report")
 console.log("Real Keycloak PKCE and cross-replica browser-session checks passed")
}catch(error){console.error(error.message);process.exitCode=1}
finally{
 for(const name of resources.reverse()){
  const found=await command(["inspect","--format",'{{index .Config.Labels "helmsman.test.run"}}',name],{allowFailure:true,signal:false})
  if(found.code===0){
   if(found.stdout.trim()!==id){console.error("Unexpected container ownership; cleanup refused");process.exitCode=1;continue}
   const removed=await command(["rm","--force","--volumes",name],{allowFailure:true,signal:false})
   if(removed.code!==0){console.error("Owned test container cleanup failed");process.exitCode=1}
  }
 }
 if(networkCreated){
  const removed=await command(["network","rm",prefix],{allowFailure:true,signal:false})
  if(removed.code!==0){console.error("Owned test network cleanup failed");process.exitCode=1}
 }
 if(temporary){
  const actual=await realpath(temporary),parent=await realpath(tmp)
  if(path.dirname(actual)!==parent||!path.basename(actual).startsWith("keycloak-"))throw new Error("Unexpected identity-provider fixture path; refusing cleanup")
  for(const name of ["db_password","realm.json"]){try{await chmod(path.join(actual,name),0o600)}catch(error){if(error.code!=="ENOENT")throw error}}
  await rm(actual,{recursive:true,force:true})
 }
 process.removeListener("SIGINT",stop);process.removeListener("SIGTERM",stop)
}
