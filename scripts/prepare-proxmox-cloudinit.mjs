import {spawnSync} from "node:child_process"
import {mkdirSync,writeFileSync} from "node:fs"
import {fileURLToPath} from "node:url"
import {resolve,join} from "node:path"
const repo=fileURLToPath(new URL("..",import.meta.url)),directory=join(repo,"deployments/terraform/proxmox")
const vars=resolve(process.argv[2]||join(directory,"terraform.tfvars.json"))
const result=spawnSync(process.env.TERRAFORM_BIN||"terraform",["console","-no-color","-var-file="+vars],{cwd:directory,input:"jsonencode(local.cloud_init)\n",encoding:"utf8"})
if(result.error)throw result.error
if(result.status!==0)throw new Error(result.stderr)
const documents=JSON.parse(JSON.parse(result.stdout.trim())),target=join(repo,"tmp/proxmox-cloud-init")
mkdirSync(target,{recursive:true,mode:0o700})
for(const [name,content] of Object.entries(documents)){
 if(!/^[a-z][a-z0-9-]{0,61}[a-z0-9]$/.test(name)||typeof content!=="string"||!content.startsWith("#cloud-config\n")||content.includes("PRIVATE KEY"))throw new Error("Unsafe cloud-init output")
 writeFileSync(join(target,"helmsman-"+name+".yaml"),content,{mode:0o600})
 console.log("Prepared public cloud-init:",name)
}
