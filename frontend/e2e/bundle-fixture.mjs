import { createHash } from "node:crypto"
export function generatedBundle(graph) {
  const cp = graph.nodes.find((node) => node.type === "control-plane")
  const sha = (content) => createHash("sha256").update(content).digest("hex")
  const config = "# Server kubeadm fixture\napiVersion: kubeadm.k8s.io/v1beta4\n"
  const artifacts = [
    { path: "README.md", content: "Server installation instructions\n", mode: "0644", kind: "documentation", node_id: "" },
    { path: "hosts/cp-01/kubeadm-init.yaml", content: config, mode: "0600", kind: "config", node_id: cp.id },
    { path: "hosts/cp-01/prepare.sh", content: "#!/usr/bin/env bash\n# Server prepare fixture\n", mode: "0700", kind: "script", node_id: cp.id },
    { path: "hosts/cp-01/init.sh", content: "#!/usr/bin/env bash\n# Server init fixture\n", mode: "0700", kind: "script", node_id: cp.id },
    { path: "provision.sh", content: "#!/usr/bin/env bash\n# Server provision fixture\n", mode: "0700", kind: "script", node_id: "" },
    { path: "join.sh", content: "#!/usr/bin/env bash\n# Server join fixture\n", mode: "0700", kind: "script", node_id: "" },
  ].map((file) => ({ ...file, sha256: sha(file.content) }))
  const steps = [
    { id: "prepare-cp", node_id: cp.id, host: cp.ip, stage: 0, title: "Prepare Control Plane", artifact_path: "hosts/cp-01/prepare.sh", depends_on: [], scope: "host" },
    { id: "init-cp", node_id: cp.id, host: cp.ip, stage: 1, title: "Initialize Control Plane", artifact_path: "hosts/cp-01/init.sh", depends_on: ["prepare-cp"], scope: "host" },
  ]
  const bundle = { bundle_version: "1", topology_hash: "a".repeat(64), catalog_revision: "browser-fixture", artifacts, steps, warnings: [], kubeadm_config: config, provision_script: artifacts[4].content, join_script: artifacts[5].content }
  const manifest = JSON.stringify({ bundle_version: "1", topology_hash: bundle.topology_hash, catalog_revision: bundle.catalog_revision, steps, warnings: [], files: artifacts.map(({ path, mode, sha256, node_id }) => ({ path, mode, sha256, node_id })) })
  artifacts.push({ path: "manifest.json", content: manifest, mode: "0644", kind: "config", node_id: "", sha256: sha(manifest) })
  return bundle
}
