import {readFileSync} from "node:fs"
import {validateFrontendNodeVersions} from "./frontend-node-version.mjs"
import {spawnSync} from "node:child_process"
import assert from "node:assert/strict"
validateFrontendNodeVersions(readFileSync("frontend/Dockerfile","utf8"),JSON.parse(readFileSync("frontend/package.json","utf8")))
const r=spawnSync("docker",["compose","-f","deployments/docker-compose/docker-compose.yml","config","--format","json","--no-env-resolution"],{encoding:"utf8",env:{...process.env,MSYS_NO_PATHCONV:"1"}})
if(r.error)throw r.error
assert.equal(r.status,0,r.stderr)
const {services}=JSON.parse(r.stdout)
const ports={auth:8081,storage:8080,topology:8082,provisioner:8083,executor:8084,catalog:8085,"api-gateway":8000}
for(const [name,service] of Object.entries(services)){
 assert.equal(service.container_name,undefined)
 if(name==="postgres"){
  assert.equal(service.ports,undefined)
  assert.ok(service.volumes.some(volume=>volume.type==="volume"&&volume.target==="/var/lib/postgresql"),"PostgreSQL 18+ requires a versioned data directory under /var/lib/postgresql")
  assert.ok(!service.volumes.some(volume=>volume.target==="/var/lib/postgresql/data"))
  continue
 }
 assert.equal(service.user,"65532:65532");assert.equal(service.read_only,true)
 assert.deepEqual(service.cap_drop,["ALL"]);assert.ok(service.security_opt.includes("no-new-privileges:true"))
 assert.ok(service.tmpfs.every(path=>path.startsWith("/")&&path.includes("size=")))
 assert.ok(service.tmpfs.includes("/tmp:size=64m,mode=1777"))
 if(ports[name])assert.equal(service.environment.PORT,String(ports[name]))
}
for(const [name,port] of Object.entries(ports)){
 if(name!=="api-gateway")assert.equal(services["api-gateway"].environment[name.toUpperCase()+"_URL"],"http://"+name+":"+port)
}
assert.equal(services.frontend.environment.HELMSMAN_API_URL,"http://api-gateway:8000")
assert.equal(services.provisioner.environment.EXECUTION_ENABLED,"false")
assert.equal(services.executor.environment.EXECUTION_ENABLED,"false")
console.log("Compose ports, dependencies, tmpfs, secrets and runtime restrictions verified")
