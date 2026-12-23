import {waitForPostgres,recoveryDiagnostics} from "./database-recovery-support.mjs"
import {spawn,execFileSync} from "node:child_process"
import {testPostgresImage,postgresMajor,validatePostgresServerVersion} from "./postgres-version.mjs"
import {randomBytes,randomUUID} from "node:crypto"
import {mkdir,mkdtemp,writeFile,realpath,chmod,rm} from "node:fs/promises"
import path from "node:path"
import {fileURLToPath} from "node:url"

const root=path.resolve(path.dirname(fileURLToPath(import.meta.url)),"..")
const id=randomUUID().replaceAll("-",""),prefix="helmsman-recovery-"+id,label="helmsman.test.run="+id
const database=prefix+"-db",resources=[]
const controller=new AbortController(),stop=()=>controller.abort()
process.once("SIGINT",stop);process.once("SIGTERM",stop)
const mount=(source,target,readonly=false)=>["--mount","type=bind,source="+source+",target="+target+(readonly?",readonly":"")]
const goImage=process.env.HELMSMAN_RECOVERY_GO_IMAGE||"golang:1.27.5"
let temporary,networkCreated=false,report
async function command(args,{input,allowFailure=false,signal=controller.signal}={}){
 const result=await new Promise((resolve,reject)=>{
  const child=spawn("docker",args,{windowsHide:true,stdio:["pipe","pipe","pipe"],...(signal===false?{}:{signal})})
  const out=[],err=[]
  child.stdout.on("data",value=>out.push(value));child.stderr.on("data",value=>err.push(value))
  child.stdin.on("error",()=>{});child.stdin.end(input)
  child.once("error",reject);child.once("close",code=>{
   resolve({code,stdout:Buffer.concat(out).toString(),stderr:Buffer.concat(err).toString()})
  })
 })
 if(result.code&&!allowFailure){
  if(report)await writeFile(path.join(report,"failure.log"),recoveryDiagnostics(result,[password]),{mode:0o600})
  throw new Error("Isolated recovery docker "+args[0]+" failed (exit "+result.code+"); inspect the local test report")
 }
 return result
}
const dbExec=(...args)=>command(["exec",database,...args])
async function goTest(phase){
 const dbName="helmsman_recovery_"+(phase==="SeedSource"?"source":"target"),name=prefix+"-"+phase.toLowerCase()
 const envFile=path.join(temporary,phase+".env")
 await writeFile(envFile,"HELMSMAN_TEST_RECOVERY_DATABASE_URL=postgres://helmsman_test:"+password+"@"+database+":5432/"+dbName+"?sslmode=disable\nHELMSMAN_TEST_RECOVERY_CONFIRM=isolated-disposable-databases\nGOTOOLCHAIN=go1.27.5\n",{mode:0o600})
 resources.push(name)
 const result=await command(["run","--rm","--name",name,"--label",label,"--network",prefix,"--env-file",envFile,
  ...mount(temporary,"/input",true),"--mount","type=volume,source=helmsman-test-gocache,target=/root/.cache/go-build",
  "--mount","type=volume,source=helmsman-test-modcache,target=/go/pkg/mod",goImage,"bash","-ec",
  "mkdir -p /workspace; tar -xf /input/source.tar -C /workspace; cd /workspace/backend/shared; go test -race -count=1 -timeout=3m -run '^TestRecovery"+phase+"$' -v ./migrations"],{allowFailure:true})
 await writeFile(path.join(report,phase+".log"),recoveryDiagnostics(result,[password]))
 if(result.code)throw new Error("Recovery "+phase+" verification failed")
}
const password=randomBytes(32).toString("hex")
try{
 const tmp=path.join(root,"tmp")
 await mkdir(tmp,{recursive:true});temporary=await mkdtemp(path.join(tmp,"database-recovery-"));await chmod(temporary,0o700)
 report=path.join(tmp,"database-recovery-reports",id);await mkdir(report,{recursive:true,mode:0o700})
 console.log("Disposable database recovery lab: "+prefix)
 console.log("Report: "+path.relative(root,report))
 await command(["network","create","--label",label,prefix]);networkCreated=true
 await writeFile(path.join(temporary,"db_password"),password+"\n",{mode:0o444})
 resources.push(database)
 await command(["run","-d","--name",database,"--label",label,"--network",prefix,
  "-e","POSTGRES_USER=helmsman_test","-e","POSTGRES_DB=helmsman_recovery_source","-e","POSTGRES_PASSWORD_FILE=/run/secrets/password",
  ...mount(path.join(temporary,"db_password"),"/run/secrets/password",true),...mount(path.join(root,"scripts"),"/scripts",true),testPostgresImage])
 await waitForPostgres(command,database,{databaseName:"helmsman_recovery_source",signal:controller.signal})
 const serverVersion=await dbExec("psql","-X","-v","ON_ERROR_STOP=1","-U","helmsman_test","-d","helmsman_recovery_source","-Atc","SHOW server_version_num")
 const serverVersionNum=validatePostgresServerVersion(serverVersion.stdout)
 console.log("Verified PostgreSQL server_version_num: "+serverVersionNum)
 for(const db of ["helmsman_recovery_target","helmsman_recovery_invalid"])await dbExec("createdb","-U","helmsman_test",db)
 const names=[...new Set(execFileSync("git",["ls-files","-z","--cached","--others","--exclude-standard"],{cwd:root}).toString().split("\0").filter(Boolean))]
 for(const name of names)if(!(await realpath(path.join(root,name))).startsWith(root+path.sep))throw new Error("Source snapshot escapes the checkout")
 const list=path.join(temporary,"source-files");await writeFile(list,names.join("\0")+"\0")
 execFileSync("tar",["-cf",path.relative(root,path.join(temporary,"source.tar")),"--null","-T",path.relative(root,list)],{cwd:root})
 console.log("Creating current-schema data and a previously running execution")
 await goTest("SeedSource")
 const script=(databaseName,name,...args)=>command(["exec","-e","PGUSER=helmsman_test","-e","PGDATABASE="+databaseName,database,"sh","/scripts/"+name,...args],{allowFailure:true})
 const backup=await script("helmsman_recovery_source","backup-database.sh","/tmp/recovery.dump")
 if(backup.code)throw new Error("Consistent custom-format backup failed")
 const duplicate=await script("helmsman_recovery_source","backup-database.sh","/tmp/recovery.dump")
 if(duplicate.code===0)throw new Error("Existing backup was overwritten")
 // A truncated archive with a valid header must fail inside the transaction.
 await dbExec("sh","-ec",'size=$(wc -c < /tmp/recovery.dump); head -c "$((size - 128))" /tmp/recovery.dump > /tmp/truncated.dump')
 await dbExec("pg_restore","--list","/tmp/truncated.dump")
 const invalid=await script("helmsman_recovery_invalid","restore-database.sh","/tmp/truncated.dump")
 if(invalid.code===0)throw new Error("Truncated backup was accepted")
 const empty=await dbExec("psql","-X","-v","ON_ERROR_STOP=1","-U","helmsman_test","-d","helmsman_recovery_invalid","-Atc","SELECT count(*) FROM pg_tables WHERE schemaname='public'")
 if(empty.stdout.trim()!=="0")throw new Error("Failed restore left partial tables")
 // A valid table-only archive reaches SQL restore, then fails credential reset.
 await dbExec("pg_dump","-U","helmsman_test","-d","helmsman_recovery_source","--format=custom","--section=pre-data","--table=public.users","--file=/tmp/incomplete-schema.dump")
 const incomplete=await script("helmsman_recovery_invalid","restore-database.sh","/tmp/incomplete-schema.dump")
 if(incomplete.code===0)throw new Error("Incomplete Helmsman schema was accepted")
 const rolledBack=await dbExec("psql","-X","-v","ON_ERROR_STOP=1","-U","helmsman_test","-d","helmsman_recovery_invalid","-Atc","SELECT count(*) FROM pg_tables WHERE schemaname='public'")
 if(rolledBack.stdout.trim()!=="0")throw new Error("Credential-reset failure left a partially restored database")
 const restored=await script("helmsman_recovery_target","restore-database.sh","/tmp/recovery.dump")
 await writeFile(path.join(report,"restore.log"),(restored.stdout+restored.stderr).replaceAll(password,"[redacted]"))
 if(restored.code)throw new Error("Restore into the empty target failed")
 const nonempty=await script("helmsman_recovery_target","restore-database.sh","/tmp/recovery.dump")
 if(nonempty.code===0)throw new Error("Nonempty restore target was accepted")
 console.log("Verifying binary data, revision history, access data and execution fencing")
 await goTest("VerifyTarget")
 await writeFile(path.join(report,"result.json"),JSON.stringify({passed:true,postgres:postgresMajor(testPostgresImage),serverVersionNum,checks:["consistent custom archive","no backup overwrite","corrupt archive rejection","transaction rollback","nonempty target rejection","migrations","history","binary archives","team rights","templates","credential reset","execution fencing"]},null,2)+"\n")
 console.log("Real PostgreSQL backup/restore checks passed")
}catch(error){console.error(error.message);process.exitCode=1}
finally{
 for(const name of resources.reverse()){
  const ownership=await command(["inspect","--format",'{{index .Config.Labels "helmsman.test.run"}}',name],{allowFailure:true,signal:false})
  if(ownership.code===0){
   if(ownership.stdout.trim()!==id){console.error("Unexpected container ownership; cleanup refused");process.exitCode=1;continue}
   const result=await command(["rm","--force","--volumes",name],{allowFailure:true,signal:false})
   if(result.code){console.error("Owned recovery container cleanup failed");process.exitCode=1}
  }
 }
 if(networkCreated){
  const result=await command(["network","rm",prefix],{allowFailure:true,signal:false})
  if(result.code){console.error("Owned recovery network cleanup failed");process.exitCode=1}
 }
 if(temporary){
  const actual=await realpath(temporary),parent=await realpath(path.join(root,"tmp"))
  if(path.dirname(actual)!==parent||!path.basename(actual).startsWith("database-recovery-"))throw new Error("Unexpected fixture path; cleanup refused")
  try{await chmod(path.join(actual,"db_password"),0o600)}catch(error){if(error.code!=="ENOENT")throw error}
  await rm(actual,{recursive:true,force:true})
 }
 process.removeListener("SIGINT",stop);process.removeListener("SIGTERM",stop)
}
