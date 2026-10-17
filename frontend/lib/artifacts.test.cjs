const { test } = require("node:test")
const assert = require("node:assert/strict")
const { verifyGeneratedBundle, bundleTar } = require("./artifacts.ts")
const { mkdtempSync, writeFileSync, rmSync, readFileSync, statSync } = require("node:fs")
const { tmpdir } = require("node:os")
const { join, resolve, relative, isAbsolute } = require("node:path")
const { execFileSync } = require("node:child_process")

const graph = { nodes: [{ id: "cp", type: "control-plane", name: "cp-01", ip: "10.0.0.10", properties: {} }], edges: [] }
async function fixture() {
  const { generatedBundle } = await import("../e2e/bundle-fixture.mjs")
  return generatedBundle(graph)
}
test("canonical bundle verifies checksums, aliases, manifest and installation dependencies", async () => {
  const bundle = await fixture()
  assert.equal(await verifyGeneratedBundle(bundle, graph), bundle)
  for (const mutate of [
    (b) => { b.artifacts[0].content += "changed" },
    (b) => { b.artifacts[0].path = "../outside.sh" },
    (b) => { b.artifacts.push(b.artifacts[0]) },
    (b) => { b.steps[0].depends_on = [b.steps[1].id] },
    (b) => { b.steps[1].artifact_path = "absent.sh" },
    (b) => { b.artifacts[2].node_id = "another-project-node" },
    (b) => { b.kubeadm_config = "local replacement" },
    (b) => { b.artifacts.pop() },
  ]) {
    const changed = structuredClone(bundle)
    mutate(changed)
    await assert.rejects(verifyGeneratedBundle(changed, graph))
  }
})
test("TAR export is deterministic and a standard extractor restores exact content and modes", async (t) => {
  const bundle = await fixture()
  const archive = bundleTar(bundle.artifacts)
  assert.deepEqual(bundleTar([...bundle.artifacts].reverse()), archive)
  const directory = mkdtempSync(join(tmpdir(), "helmsman-bundle-"))
  const withinTemp = relative(resolve(tmpdir()), resolve(directory))
  assert.ok(withinTemp.startsWith("helmsman-bundle-") && !withinTemp.includes("..") && !isAbsolute(withinTemp))
  t.after(() => rmSync(directory, { recursive: true, force: true }))
  const file = join(directory, "bundle.tar")
  writeFileSync(file, archive)
  execFileSync("tar", ["-xf", "bundle.tar"], { cwd: directory })
  for (const artifact of bundle.artifacts) {
    assert.equal(readFileSync(join(directory, artifact.path), "utf8"), artifact.content)
    if (process.platform !== "win32") assert.equal(statSync(join(directory, artifact.path)).mode & 0o777, parseInt(artifact.mode, 8))
  }
})
test("archive paths cannot escape the extraction directory or replace directory entries", async () => {
  const bundle = await fixture()
  for (const path of ["/root/init.sh", "../init.sh", "hosts/../init.sh", "C:/init.sh", "hosts\\init.sh", "hosts//init.sh", "hosts/", "."]) {
    const files = structuredClone(bundle.artifacts)
    files[0].path = path
    assert.throws(() => bundleTar(files))
  }
})

test("TAR download creates a browser Blob with the exact archive bytes", async () => {
  const bundle = await fixture()
  const archive = bundleTar(bundle.artifacts)
  assert.ok(archive.buffer instanceof ArrayBuffer)
  const blob = new Blob([archive], { type: "application/x-tar" })
  assert.equal(blob.type, "application/x-tar")
  assert.deepEqual(new Uint8Array(await blob.arrayBuffer()), archive)
})
