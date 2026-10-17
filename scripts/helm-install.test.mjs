import test from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { createRequire } from "node:module";
import { spawnSync } from "node:child_process";
const require = createRequire(new URL("../frontend/package.json", import.meta.url));
const { parse } = require("yaml");
const workflow = parse(fs.readFileSync(new URL("../.github/workflows/ci.yml", import.meta.url), "utf8"));
const installer = workflow.jobs.deployments.steps.find((step) => step.name === "Install verified Helm")?.run;
assert.ok(installer, "CI must contain the Helm installer");

function runInstaller({ corruptArchive = false, unavailableChecksum = false } = {}) {
  const temporaryDirectory = fs.realpathSync(os.tmpdir());
  const root = fs.mkdtempSync(path.join(temporaryDirectory, "helmsman-installer-"));
  try {
    const bin = path.join(root, "bin");
    fs.mkdirSync(bin);
    const archive = "helm archive fixture";
    fs.writeFileSync(path.join(bin, "curl"), String.raw`#!/usr/bin/env bash
set -euo pipefail
url=""
output=""
while (( $# )); do
  case "$1" in
    -o) output="$2"; shift 2 ;;
    --retry) shift 2 ;;
    https://*) url="$1"; shift ;;
    *) shift ;;
  esac
done
if [[ "$url" == *.sha256sum ]]; then
  [[ "$UNAVAILABLE_CHECKSUM" != "true" ]] || exit 22
  name="$(basename "$url" .sha256sum)"
  printf '%s  %s\n' "$EXPECTED_DIGEST" "$name" > "$output"
else
  printf '%s' "$ARCHIVE_CONTENT" > "$output"
  if [[ "$CORRUPT_ARCHIVE" == "true" ]]; then printf 'modified' >> "$output"; fi
fi
`, { mode: 0o755 });
    fs.writeFileSync(path.join(bin, "tar"), String.raw`#!/usr/bin/env bash
set -euo pipefail
[[ "$1" == "-xzf" && -f "$2" && "$3" == "linux-amd64/helm" ]] || exit 64
echo tar >> "$TRACE"
mkdir -p linux-amd64
printf 'verified Helm fixture' > linux-amd64/helm
`, { mode: 0o755 });
    fs.writeFileSync(path.join(bin, "sudo"), String.raw`#!/usr/bin/env bash
set -euo pipefail
[[ "$1" == "install" && -f "$2" && "$3" == "/usr/local/bin/helm" ]] || exit 65
echo install >> "$TRACE"
cp "$2" "$INSTALL_TARGET"
`, { mode: 0o755 });
    const trace = path.join(root, "trace");
    const destination = path.join(root, "installed");
    const result = spawnSync("bash", ["--noprofile", "--norc", "-eo", "pipefail", "-c", installer], {
      cwd: root, encoding: "utf8", timeout: 10_000,
      env: {
        ...process.env, PATH: bin + path.delimiter + process.env.PATH,
        ARCHIVE_CONTENT: archive,
        EXPECTED_DIGEST: createHash("sha256").update(archive).digest("hex"),
        CORRUPT_ARCHIVE: String(corruptArchive), UNAVAILABLE_CHECKSUM: String(unavailableChecksum),
        TRACE: trace, INSTALL_TARGET: destination,
      },
    });
    if (result.error) throw result.error;
    return {
      ...result,
      trace: fs.existsSync(trace) ? fs.readFileSync(trace, "utf8").trim().split("\n") : [],
      installed: fs.existsSync(destination) ? fs.readFileSync(destination, "utf8") : null,
    };
  } finally {
    assert.equal(path.dirname(root), temporaryDirectory);
    assert.ok(path.basename(root).startsWith("helmsman-installer-"));
    fs.rmSync(root, { recursive: true, force: true });
  }
}
test("CI extracts and installs Helm only after the official filename passes checksum verification", () => {
  const result = runInstaller();
  assert.equal(result.status, 0, result.stdout + result.stderr);
  assert.deepEqual(result.trace, ["tar", "install"]);
  assert.equal(result.installed, "verified Helm fixture");
});
test("a corrupted Helm archive fails CI before extraction or installation", () => {
  const result = runInstaller({ corruptArchive: true });
  assert.notEqual(result.status, 0);
  assert.match(result.stdout + result.stderr, /FAILED/);
  assert.deepEqual(result.trace, []);
  assert.equal(result.installed, null);
});
test("an unavailable checksum fails CI before extraction or installation", () => {
  const result = runInstaller({ unavailableChecksum: true });
  assert.equal(result.status, 22);
  assert.deepEqual(result.trace, []);
  assert.equal(result.installed, null);
});
