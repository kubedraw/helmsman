import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { spawnSync } from "node:child_process";

function run({ failGo = false, failReport = false, mode = "unit", database = "" } = {}) {
  const temporaryDirectory = fs.realpathSync(os.tmpdir());
  const root = fs.mkdtempSync(path.join(temporaryDirectory, "helmsman-ci-"));
  try {
    for (const directory of ["scripts", "bin", "backend/a", "cli"]) fs.mkdirSync(path.join(root, directory), { recursive: true });
    fs.copyFileSync(new URL("./test-go.sh", import.meta.url), path.join(root, "scripts/test-go.sh"));
    fs.writeFileSync(path.join(root, "backend/a/go.mod"), "module fixture/a\n");
    fs.writeFileSync(path.join(root, "cli/go.mod"), "module fixture/cli\n");
    fs.writeFileSync(path.join(root, "bin/go"), "#!/usr/bin/env bash\necho \"$*\" >> \"$CALLS\"\necho 'FAIL fixture/a'\nexit " + (failGo ? "7" : "0") + "\n", { mode: 0o755 });
    fs.writeFileSync(path.join(root, "bin/go-junit-report"), "#!/usr/bin/env bash\nexit " + (failReport ? "9" : "0") + "\n", { mode: 0o755 });
    const calls = path.join(root, "calls");
    const result = spawnSync("bash", ["scripts/test-go.sh", mode], {
      cwd: root, encoding: "utf8",
      env: { ...process.env, PATH: path.join(root, "bin") + path.delimiter + process.env.PATH, CALLS: calls, HELMSMAN_TEST_DATABASE_URL: database },
    });
    if (result.error) throw result.error;
    return { ...result, calls: fs.existsSync(calls) ? fs.readFileSync(calls, "utf8") : "" };
  } finally {
    assert.equal(path.dirname(root), temporaryDirectory);
    assert.ok(path.basename(root).startsWith("helmsman-ci-"));
    fs.rmSync(root, { recursive: true, force: true });
  }
}
test("ошибка go test сохраняется после успешного JUnit и проверяется CLI", () => {
  const result = run({ failGo: true });
  assert.equal(result.status, 1, result.stderr);
  assert.equal(result.calls.trim().split("\n").length, 2);
});
test("ошибка генератора отчёта также останавливает CI", () => {
  const result = run({ failReport: true });
  assert.equal(result.status, 1, result.stderr);
});
test("успешные проверки дают exit 0", () => assert.equal(run().status, 0));
test("integration не может незаметно пропустить PostgreSQL", () => {
  const result = run({ mode: "integration" });
  assert.notEqual(result.status, 0);
  assert.equal(result.calls, "");
});
test("integration включает race и тег integration", () => {
  const result = run({ mode: "integration", database: "postgres://fixture" });
  assert.equal(result.status, 0, result.stderr);
  assert.match(result.calls, /test -v -race -tags=integration/);
});
