import assert from "node:assert/strict"
import { spawnSync } from "node:child_process"
import { mkdtempSync, mkdirSync, readFileSync, realpathSync, rmSync, symlinkSync, writeFileSync } from "node:fs"
import { tmpdir } from "node:os"
import { dirname, join, relative, resolve } from "node:path"
import { createRequire } from "node:module"
import { fileURLToPath, pathToFileURL } from "node:url"
import { test } from "node:test"
import { parse } from "yaml"

const frontend = resolve(dirname(fileURLToPath(import.meta.url)), "..")
const repository = resolve(frontend, "..")
const require = createRequire(import.meta.url)
const pkg = JSON.parse(readFileSync(join(frontend, "package.json"), "utf8"))
const eslint = join(dirname(require.resolve("eslint/package.json")), "bin/eslint.js")
const next = require.resolve("next/dist/bin/next")
const workflow = parse(readFileSync(join(repository, ".github/workflows/go-ci.yml"), "utf8"))

function temporaryProject(t) {
  const parent = realpathSync(tmpdir())
  const directory = mkdtempSync(join(parent, "helmsman-quality-"))
  t.after(() => {
    // Only remove the directory created by this test; node_modules is a junction.
    assert.equal(dirname(directory), parent)
    assert.ok(relative(parent, directory).startsWith("helmsman-quality-"))
    rmSync(directory, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 })
  })
  return directory
}

function lint(source) {
  const args = pkg.scripts.lint.split(/\s+/).slice(1)
  assert.ok(args.includes("."), "lint must check the frontend directory")
  args.splice(args.indexOf("."), 1, "--stdin")
  return spawnSync(process.execPath, [eslint, ...args, "--stdin-filename", "app/quality-fixture.tsx", "--format", "json"], {
    cwd: frontend,
    input: source,
    encoding: "utf8",
    timeout: 60_000,
  })
}

test("lint accepts valid TSX and rejects TypeScript lint errors", () => {
  const valid = lint("export default function Page() { return <div>ok</div> }")
  assert.equal(valid.status, 0, valid.stderr || valid.stdout)
  const invalid = lint("export const value: any = 1")
  assert.equal(invalid.status, 1, invalid.stderr || invalid.stdout)
  assert.ok(JSON.parse(invalid.stdout)[0].messages.some((message) => message.ruleId === "@typescript-eslint/no-explicit-any"))
})

test("lint warnings fail the same command used by CI", () => {
  const result = lint("const unused = 1; export default function Page() { return <div>ok</div> }")
  const [report] = JSON.parse(result.stdout)
  assert.equal(report.errorCount, 0)
  assert.ok(report.warningCount > 0)
  assert.equal(result.status, 1, "warning-only lint must fail")
})

test("Next production build rejects a type error with the project configuration", { timeout: 120_000 }, (t) => {
  const directory = temporaryProject(t)
  mkdirSync(join(directory, "app"))
  symlinkSync(join(frontend, "node_modules"), join(directory, "node_modules"), "junction")
  writeFileSync(join(directory, "package.json"), JSON.stringify({
    name: "helmsman-build-fixture",
    private: true,
    dependencies: { next: pkg.dependencies.next, react: pkg.dependencies.react, "react-dom": pkg.dependencies["react-dom"] },
    devDependencies: { typescript: pkg.devDependencies.typescript, "@types/react": pkg.devDependencies["@types/react"], "@types/node": pkg.devDependencies["@types/node"] },
  }))
  writeFileSync(join(directory, "tsconfig.json"), JSON.stringify({
    compilerOptions: { strict: true, noEmit: true, skipLibCheck: true, jsx: "react-jsx", moduleResolution: "bundler", module: "esnext", esModuleInterop: true, target: "ES2017" },
    include: ["app/**/*.tsx"],
  }))
  const configUrl = pathToFileURL(join(frontend, "next.config.mjs")).href
  writeFileSync(join(directory, "next.config.mjs"),
    "import config from " + JSON.stringify(configUrl) + "\nexport default { ...config, outputFileTracingRoot: " + JSON.stringify(directory) + " }\n")
  writeFileSync(join(directory, "app/layout.tsx"),
    "export default function Layout({ children }: { children: React.ReactNode }) { return <html><body>{children}</body></html> }")
  writeFileSync(join(directory, "app/page.tsx"),
    'export default function Page() { const value: number = "wrong"; return <div>{value}</div> }')
  const result = spawnSync(process.execPath, [next, "build", "--webpack"], {
    cwd: directory,
    env: { ...process.env, NEXT_TELEMETRY_DISABLED: "1", CI: "true" },
    encoding: "utf8",
    timeout: 110_000,
  })
  const output = result.stdout + result.stderr
  assert.equal(result.error, undefined, String(result.error))
  assert.notEqual(result.status, 0, "production build must fail on a type error")
  assert.match(output, /not assignable to type 'number'/, output)
})

for (const check of ["build", "vet"]) {
  test("Go CI " + check + " stops on the first failing module", (t) => {
    const directory = temporaryProject(t)
    mkdirSync(join(directory, "scripts"))
    mkdirSync(join(directory, "bin"))
    writeFileSync(join(directory, "scripts/check-backend.sh"), readFileSync(join(repository, "scripts/check-backend.sh")))
    for (const name of ["a-good", "b-broken", "c-good"]) {
      mkdirSync(join(directory, "backend", name), { recursive: true })
      writeFileSync(join(directory, "backend", name, "go.mod"), "module example.test/" + name + "\ngo 1.22\n")
    }
    writeFileSync(join(directory, "bin/go"), [
      "#!/usr/bin/env bash",
      "set -euo pipefail",
      'module="${PWD##*/}"',
      "printf '%s %s\\n' \"$1\" \"$module\" >> \"$CHECK_LOG\"",
      'if [[ "$1" == "$FAIL_GO_COMMAND" && "$module" == "b-broken" ]]; then',
      "  exit 39",
      "fi",
      "",
    ].join("\n"), { mode: 0o755 })
    mkdirSync(join(directory, "cli"))
    writeFileSync(join(directory, "cli/go.mod"), "module example.test/cli\n")
    const step = workflow.jobs.vet.steps.find((candidate) => candidate.run?.includes("bash scripts/check-backend.sh " + check))
    assert.ok(step, "CI must invoke the backend " + check + " helper")
    const command = 'export PATH="$PWD/bin:$PATH"\nexport CHECK_LOG="$PWD/check.log"\n' + step.run
    const run = (fail) => spawnSync("bash", ["--noprofile", "--norc", "-eo", "pipefail", "-c", command], {
      cwd: directory,
      env: { ...process.env, FAIL_GO_COMMAND: fail },
      encoding: "utf8",
      timeout: 10_000,
    })
    const failed = run(check)
    assert.equal(failed.error, undefined, String(failed.error))
    assert.equal(failed.status, 39, failed.stdout + failed.stderr)
    assert.deepEqual(readFileSync(join(directory, "check.log"), "utf8").trim().split("\n"), [check + " a-good", check + " b-broken"])
    writeFileSync(join(directory, "check.log"), "")
    const passed = run("none")
    assert.equal(passed.status, 0, passed.stdout + passed.stderr)
    assert.deepEqual(readFileSync(join(directory, "check.log"), "utf8").trim().split("\n"), [check + " a-good", check + " b-broken", check + " c-good", check + " cli"])
  })
}

test("Go CI tests preserve failures after JUnit generation", () => {
  const childEnvironment = { ...process.env }
  delete childEnvironment.NODE_TEST_CONTEXT
  const result = spawnSync(process.execPath, ["--test", join(repository, "scripts/test-go.test.mjs")], {
    cwd: repository, env: childEnvironment, encoding: "utf8", timeout: 15_000,
  })
  assert.equal(result.error, undefined, String(result.error))
  assert.equal(result.status, 0, result.stdout + result.stderr)
  assert.match(result.stdout, /tests 5|1\.\.5/)
})
