import {spawnSync} from "node:child_process"
import {readFileSync,writeFileSync,mkdtempSync,rmSync} from "node:fs"
import {createRequire} from "node:module"
import {tmpdir} from "node:os"
import {join} from "node:path"
import assert from "node:assert/strict"
const require=createRequire(new URL("../frontend/package.json",import.meta.url))
const YAML=require("yaml"),helm=process.env.HELM_BIN||"helm",chart="deployments/helm/helmsman"
function run(args,ok=true){const r=spawnSync(helm,args,{encoding:"utf8"});if(r.error)throw r.error;if(ok)assert.equal(r.status,0,r.stderr+r.stdout);else assert.notEqual(r.status,0,"invalid values accepted");return r.stdout.replace(/\r\n/g,"\n")}
run(["lint",chart,"--strict"])
const rendered=run(["template","helmsman",chart,"--namespace","helmsman"])
const snapshot="deployments/kubernetes/helmsman.yaml"
if(process.argv.includes("--write"))writeFileSync(snapshot,rendered)
else assert.equal(readFileSync(snapshot,"utf8").replaceAll("\r\n","\n"),rendered,"Regenerate Kubernetes example with --write")
const dir=mkdtempSync(join(tmpdir(),"helmsman-chart-"))
try{
 const file=join(dir,"enabled.json")
 writeFileSync(file,JSON.stringify({execution:{enabled:true,inventorySecret:"test-inventory",hostCidrs:["192.0.2.0/24"]},oidc:{enabled:true,issuer:"https://idp.example.test/realms/helmsman",frontendUrl:"https://helmsman.example.test",cidrs:["198.51.100.10/32"]},ingress:{enabled:true},metrics:{enabled:true}}))
 for(const raw of [rendered,run(["template","helmsman",chart,"--namespace","helmsman","-f",file])]){
  const docs=YAML.parseAllDocuments(raw);assert.ok(docs.every(d=>d.errors.length===0))
  const resources=docs.map(d=>d.toJSON()).filter(Boolean)
  const deployments=resources.filter(r=>r.kind==="Deployment")
  assert.equal(deployments.length,8)
  for(const d of deployments){
   const p=d.spec.template.spec,c=p.containers[0]
   assert.equal(p.automountServiceAccountToken,false);assert.equal(p.securityContext.runAsUser,65532)
   assert.equal(c.securityContext.readOnlyRootFilesystem,true);assert.equal(c.securityContext.allowPrivilegeEscalation,false)
   assert.deepEqual(c.securityContext.capabilities.drop,["ALL"])
   assert.equal(c.readinessProbe.httpGet.path,"/ready");assert.equal(c.livenessProbe.httpGet.path,"/health")
   assert.equal(p.terminationGracePeriodSeconds,120)
   if(c.name!=="frontend")assert.equal(c.env.find(e=>e.name==="DB_SSL_MODE").value,"verify-full")
   const secrets=p.volumes.filter(v=>v.secret);assert.ok(secrets.every(v=>v.secret.defaultMode===288))
   if(!["auth","storage","provisioner","executor"].includes(c.name))assert.ok(secrets.every(v=>!v.secret.items?.some(i=>i.key==="db_password")))
  }
  const job=resources.find(r=>r.kind==="Job");assert.match(job.metadata.annotations["helm.sh/hook"],/pre-upgrade/);assert.equal(job.spec.template.spec.automountServiceAccountToken,false)
  assert.equal(resources.filter(r=>r.kind==="Service").length,8)
  assert.ok(resources.some(r=>r.kind==="NetworkPolicy"&&r.spec.policyTypes.includes("Egress")))
 }
 run(["template","test",chart,"--set","execution.enabled=true"],false)
 run(["template","test",chart,"--set","http.maxBodyBytes=20000000"],false)
 run(["template","test",chart,"--set","oidc.enabled=true"],false)
 run(["template","test",chart,"--set","unknownSetting=true"],false)
 console.log("Helm default/enabled manifests, secret projections, probes and invalid configurations verified")
}finally{rmSync(dir,{recursive:true,force:true})}
