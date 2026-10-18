import {spawnSync} from "node:child_process"
import {readFileSync,writeFileSync,mkdtempSync,rmSync,realpathSync} from "node:fs"
import {createRequire} from "node:module"
import {tmpdir} from "node:os"
import {join,dirname,basename} from "node:path"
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
 writeFileSync(file,JSON.stringify({execution:{enabled:true,inventorySecret:"test-inventory",hostCidrs:["192.0.2.0/24"]},oidc:{enabled:true,issuer:"https://idp.example.test/realms/helmsman",frontendUrl:"https://helmsman.example.test",cidrs:["198.51.100.10/32"]},ingress:{enabled:true},metrics:{enabled:true},tracing:{endpoint:"https://collector.example.test:4318",cidrs:["203.0.113.8/32"],sampleRatio:1}}))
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
   if(c.name!=="frontend"){
    assert.equal(c.env.find(e=>e.name==="DB_SSL_MODE").value,"verify-full")
    const endpoint=c.env.find(e=>e.name==="OTEL_EXPORTER_OTLP_ENDPOINT").value
    assert.equal(endpoint,raw===rendered?"":"https://collector.example.test:4318")
    assert.equal(c.env.find(e=>e.name==="OTEL_TRACES_SAMPLE_RATIO").value,raw===rendered?"0.1":"1")
   }
   const secrets=p.volumes.filter(v=>v.secret);assert.ok(secrets.every(v=>v.secret.defaultMode===288))
   if(!["auth","storage","provisioner","executor"].includes(c.name))assert.ok(secrets.every(v=>!v.secret.items?.some(i=>i.key==="db_password")))
  }
  const tracing=resources.find(r=>r.kind==="NetworkPolicy"&&r.metadata.name.endsWith("-tracing"))
  if(raw===rendered)assert.equal(tracing,undefined)
  else{
   assert.deepEqual(tracing.spec.egress[0].to,[{ipBlock:{cidr:"203.0.113.8/32"}}])
   assert.deepEqual(tracing.spec.egress[0].ports,[{port:4318,protocol:"TCP"}])
  }
  const job=resources.find(r=>r.kind==="Job");assert.match(job.metadata.annotations["helm.sh/hook"],/pre-upgrade/);assert.equal(job.spec.template.spec.automountServiceAccountToken,false)
  assert.equal(resources.filter(r=>r.kind==="Service").length,8)
  assert.ok(resources.some(r=>r.kind==="NetworkPolicy"&&r.spec.policyTypes.includes("Egress")))
 }
 run(["template","test",chart,"--set","execution.enabled=true"],false)
 run(["template","test",chart,"--set","http.maxBodyBytes=20000000"],false)
 run(["template","test",chart,"--set","oidc.enabled=true"],false)
 run(["template","test",chart,"--set","unknownSetting=true"],false)
 for(const setting of ["tracing.endpoint=http://collector.test","tracing.endpoint=https://collector.test?token=private-value","tracing.endpoint=https://collector.test","tracing.sampleRatio=2","tracing.exportTimeout=90s"]){
  run(["template","test",chart,"--set",setting],false)
 }
 console.log("Helm default/enabled manifests, secret projections, probes and invalid configurations verified")
}finally{const target=realpathSync(dir);assert.equal(dirname(target),realpathSync(tmpdir()));assert.ok(basename(target).startsWith("helmsman-chart-"));rmSync(target,{recursive:true,force:true})}
