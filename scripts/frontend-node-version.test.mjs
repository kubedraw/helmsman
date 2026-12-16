import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { validateFrontendNodeVersions } from "./frontend-node-version.mjs";
import { readWorkflows } from "./check-workflows.mjs";

const dockerfile = readFileSync(new URL("../frontend/Dockerfile", import.meta.url), "utf8");
const pkg = JSON.parse(readFileSync(new URL("../frontend/package.json", import.meta.url), "utf8"));
const workflows = readWorkflows();

test("builder, runtime, engines, типы и CI согласованы на Node.js 24", () => {
  assert.equal(validateFrontendNodeVersions(dockerfile, pkg, workflows), 24);
});
test("раздельное обновление builder или runtime отклоняется", () => {
  assert.throws(() => validateFrontendNodeVersions(dockerfile.replace("node:24-bookworm-slim", "node:26-bookworm-slim")), /одну major/);
  assert.throws(() => validateFrontendNodeVersions(dockerfile.replace("nodejs24-debian13", "nodejs26-debian13")), /одну major/);
});
test("patch и digest разрешены, потеря builder или nonroot runtime отклоняется", () => {
  assert.equal(validateFrontendNodeVersions(dockerfile.replace("node:24-bookworm-slim", "node:24.22.0-bookworm-slim")), 24);
  const pinned = dockerfile.replace("node:24-bookworm-slim", "node:24-bookworm-slim@sha256:" + "a".repeat(64))
    .replace("nodejs24-debian13:nonroot", "nodejs24-debian13:nonroot@sha256:" + "b".repeat(64));
  assert.equal(validateFrontendNodeVersions(pinned), 24);
  assert.throws(() => validateFrontendNodeVersions(dockerfile.replace(" AS builder", " AS different")), /одну major/);
  assert.throws(() => validateFrontendNodeVersions(dockerfile.replace(":nonroot", ":latest")), /одну major/);
});
test("engines не может разрешать другую major, типы должны соответствовать runtime", () => {
  for (const node of [">=24", "26.x", undefined]) {
    const changed = structuredClone(pkg);
    changed.engines.node = node;
    assert.throws(() => validateFrontendNodeVersions(dockerfile, changed), /engines.node/);
  }
  for (const types of ["^26", "*", undefined]) {
    const changed = structuredClone(pkg);
    changed.devDependencies["@types/node"] = types;
    assert.throws(() => validateFrontendNodeVersions(dockerfile, changed), /@types\/node/);
  }
});
test("каждый setup-node и новые задания CI проверяются", () => {
  for (const [workflowName, workflow] of Object.entries(workflows)) {
    for (const [jobName, job] of Object.entries(workflow.jobs)) {
      for (const [index, step] of (job.steps ?? []).entries()) {
        if (!step.uses?.startsWith("actions/setup-node@")) continue;
        for (const version of ["26", "lts/*", undefined]) {
          const changed = structuredClone(workflows);
          changed[workflowName].jobs[jobName].steps[index].with["node-version"] = version;
          assert.throws(() => validateFrontendNodeVersions(dockerfile, pkg, changed), /setup-node/);
        }
      }
    }
  }
  const changed = structuredClone(workflows);
  changed.ci.jobs.extra = { steps: [{ uses: "actions/setup-node@fixture", with: { "node-version": "26" } }] };
  assert.throws(() => validateFrontendNodeVersions(dockerfile, pkg, changed), /setup-node/);
});
