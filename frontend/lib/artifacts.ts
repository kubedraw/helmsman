import type { GenerateResponse, BackendTopology } from "./api"
export type Artifact = GenerateResponse["artifacts"][number]
const encoder = new TextEncoder()
const modes = new Set(["0600", "0644", "0700"])
const kinds = new Set(["script", "config", "manifest", "documentation"])
const hash = /^[a-f0-9]{64}$/

function validPath(path: string) {
  return typeof path === "string" && /^[a-zA-Z0-9._/-]+$/.test(path) && !path.startsWith("/") &&
    !path.endsWith("/") && path.split("/").every((part) => part !== "" && part !== "." && part !== "..")
}
export async function sha256(content: string) {
  const digest = await crypto.subtle.digest("SHA-256", encoder.encode(content))
  return [...new Uint8Array(digest)].map((value) => value.toString(16).padStart(2, "0")).join("")
}
function checkFiles(artifacts: Artifact[]) {
  if (!Array.isArray(artifacts) || artifacts.length === 0 || artifacts.length > 10000) throw new Error("Invalid installation files.")
  const paths = new Set<string>()
  let size = 0
  for (const file of artifacts) {
    if (!file || !validPath(file.path) || paths.has(file.path) || typeof file.content !== "string" ||
        typeof file.node_id !== "string" || !modes.has(file.mode) || !kinds.has(file.kind) || !hash.test(file.sha256)) {
      throw new Error("Invalid installation file metadata.")
    }
    paths.add(file.path)
    size += encoder.encode(file.content).length
    if (size > 32 * 1024 * 1024) throw new Error("Installation bundle exceeds the download limit.")
  }
}
export async function verifyGeneratedBundle(bundle: GenerateResponse, graph: BackendTopology) {
  if (!bundle || bundle.bundle_version !== "1" || !hash.test(bundle.topology_hash) ||
      typeof bundle.catalog_revision !== "string" || !Array.isArray(bundle.steps) || !Array.isArray(bundle.warnings)) {
    throw new Error("The server returned an invalid installation bundle.")
  }
  checkFiles(bundle.artifacts)
  const files = new Map(bundle.artifacts.map((file) => [file.path, file]))
  const nodes = new Set(graph.nodes.map((node) => node.id))
  for (const file of bundle.artifacts) {
    if (file.node_id && !nodes.has(file.node_id)) throw new Error("Installation file references another topology.")
    if (await sha256(file.content) !== file.sha256) throw new Error("Installation file checksum mismatch: " + file.path)
  }
  const steps = new Map(bundle.steps.map((step) => [step.id, step]))
  if (steps.size !== bundle.steps.length || bundle.steps.length === 0) throw new Error("Invalid installation steps.")
  for (const step of bundle.steps) {
    if (!step || typeof step.id !== "string" || !Number.isInteger(step.stage) || step.stage < 0 ||
        !["host", "cluster", "operator"].includes(step.scope) || typeof step.host !== "string" ||
        typeof step.title !== "string" || !Array.isArray(step.depends_on) ||
        !files.has(step.artifact_path) || files.get(step.artifact_path)!.kind !== "script" ||
        (step.node_id && !nodes.has(step.node_id)) || new Set(step.depends_on).size !== step.depends_on.length ||
        step.depends_on.some((id) => !steps.has(id) || steps.get(id)!.stage >= step.stage)) {
      throw new Error("Invalid installation dependency plan.")
    }
  }
  const manifest = files.get("manifest.json")
  if (!manifest) throw new Error("Installation manifest is missing.")
  let metadata: { topology_hash?: string; catalog_revision?: string; steps?: GenerateResponse["steps"]; warnings?: GenerateResponse["warnings"]; files?: { path: string; sha256: string; mode: string; node_id: string }[] }
  try { metadata = JSON.parse(manifest.content) } catch { throw new Error("Invalid installation manifest.") }
  if (metadata.topology_hash !== bundle.topology_hash || metadata.catalog_revision !== bundle.catalog_revision || JSON.stringify(metadata.steps) !== JSON.stringify(bundle.steps) || JSON.stringify(metadata.warnings) !== JSON.stringify(bundle.warnings) ||
      !Array.isArray(metadata.files) || metadata.files.length !== bundle.artifacts.length - 1 ||
      new Set(metadata.files.map((file) => file.path)).size !== metadata.files.length ||
      metadata.files.some((entry) => entry.path === "manifest.json" || files.get(entry.path)?.sha256 !== entry.sha256 ||
        files.get(entry.path)?.mode !== entry.mode || files.get(entry.path)?.node_id !== entry.node_id)) {
    throw new Error("Installation manifest does not match the downloaded files.")
  }
  if (!bundle.artifacts.some((file) => file.path.endsWith("/kubeadm-init.yaml") && file.content === bundle.kubeadm_config) ||
      files.get("provision.sh")?.content !== bundle.provision_script || files.get("join.sh")?.content !== bundle.join_script) {
    throw new Error("Installation compatibility fields do not match the canonical files.")
  }
  return bundle
}

// USTAR preserves the server's file content and modes. Fixed timestamps make exports reproducible.
export function bundleTar(artifacts: Artifact[]): Uint8Array<ArrayBuffer> {
  checkFiles(artifacts)
  const chunks: Uint8Array[] = []
  const field = (header: Uint8Array, offset: number, length: number, value: string) => {
    const bytes = encoder.encode(value)
    if (bytes.length >= length) throw new Error("Archive metadata is too long.")
    header.set(bytes, offset)
  }
  for (const file of [...artifacts].sort((a, b) => a.path.localeCompare(b.path, "en"))) {
    const header = new Uint8Array(512)
    const content = encoder.encode(file.content)
    let name = file.path, prefix = ""
    if (encoder.encode(name).length > 99) {
      const slash = name.lastIndexOf("/")
      prefix = name.slice(0, slash); name = name.slice(slash + 1)
      if (slash < 0) throw new Error("Archive path is too long.")
    }
    field(header, 0, 100, name)
    field(header, 100, 8, file.mode.padStart(7, "0"))
    field(header, 108, 8, "0000000")
    field(header, 116, 8, "0000000")
    field(header, 124, 12, content.length.toString(8).padStart(11, "0"))
    field(header, 136, 12, "00000000000")
    header.fill(32, 148, 156)
    header[156] = 48
    field(header, 257, 6, "ustar")
    field(header, 263, 3, "00")
    field(header, 345, 155, prefix)
    const checksum = header.reduce((sum, value) => sum + value, 0)
    field(header, 148, 7, checksum.toString(8).padStart(6, "0"))
    header[155] = 32
    chunks.push(header, content, new Uint8Array((512 - content.length % 512) % 512))
  }
  chunks.push(new Uint8Array(1024))
  const archive = new Uint8Array(chunks.reduce((size, chunk) => size + chunk.length, 0))
  let offset = 0
  for (const chunk of chunks) { archive.set(chunk, offset); offset += chunk.length }
  return archive
}
