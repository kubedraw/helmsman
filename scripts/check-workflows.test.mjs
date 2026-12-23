import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import { checkWorkflows, readWorkflows, validateWorkflows, validateGoToolchains } from "./check-workflows.mjs";
const workflows = readWorkflows();
const files = [
  ...workflows["go-ci"].jobs.lint.strategy.matrix.module.map((name) => name + "/go.mod"),
  ...workflows.ci.jobs.containers.strategy.matrix.dockerfile,
];
function toolchains() {
  const sources = names => Object.fromEntries(names.map(name => [name, fs.readFileSync(new URL("../" + name, import.meta.url), "utf8")]));
  return {
    workflows: readWorkflows(),
    dockerfiles: sources(workflows.ci.jobs.containers.strategy.matrix.dockerfile),
    labs: sources(["scripts/database-recovery.mjs", "scripts/keycloak-integration.mjs"]),
    modules: sources(workflows["go-ci"].jobs.lint.strategy.matrix.module.map(name => name + "/go.mod")),
  };
}
function checkToolchains(value) { validateGoToolchains(value.workflows, value.dockerfiles, value.labs, value.modules); }

test("версия Go совпадает в CI, Docker builders и интеграционных стендах", () => checkToolchains(toolchains()));
test("локальный toolchain каждого Go-модуля совпадает с проверенным Go в CI", () => {
  for (const name of Object.keys(toolchains().modules)) {
    for (const replacement of ["toolchain go1.27.4", ""]) {
      const changed = toolchains();
      changed.modules[name] = changed.modules[name].replace(/^toolchain go\S+$/m, replacement);
      assert.throws(() => checkToolchains(changed), /toolchain Go-модуля/);
    }
  }
});

test("каждый setup-go обязан использовать версию Docker builder", () => {
  for (const [workflowName, workflow] of Object.entries(workflows)) {
    for (const [jobName, job] of Object.entries(workflow.jobs)) {
      for (const [index, step] of (job.steps ?? []).entries()) {
        if (!step.uses?.startsWith("actions/setup-go@")) continue;
        const changed = toolchains();
        delete changed.workflows[workflowName].jobs[jobName].steps[index].with["go-version"];
        assert.throws(() => checkToolchains(changed), /setup-go/);
      }
    }
  }
  const changed = toolchains();
  changed.workflows.ci.jobs.extra = { steps: [{ uses: "actions/setup-go@fixture", with: { "go-version": "1.27.2" } }] };
  assert.throws(() => checkToolchains(changed), /setup-go/);
});
test("расхождение или плавающая версия Go Docker builder останавливает проверку", () => {
  for (const tag of ["1.27.2-alpine", "latest"]) {
    const changed = toolchains();
    const name = "backend/auth/Dockerfile";
    changed.dockerfiles[name] = changed.dockerfiles[name].replace(/golang:\S+/, "golang:" + tag);
    assert.throws(() => checkToolchains(changed), /Go.*Docker builder/);
  }
});
test("образ и GOTOOLCHAIN каждого интеграционного стенда проверяются независимо", () => {
  for (const name of Object.keys(toolchains().labs)) {
    for (const [expression, replacement] of [
      [/golang:\d+\.\d+\.\d+/, "golang:1.27.2"],
      [/GOTOOLCHAIN=go\d+\.\d+\.\d+/, "GOTOOLCHAIN=go1.27.2"],
      [/GOTOOLCHAIN=go\d+\.\d+\.\d+/, "GOTOOLCHAIN=auto"],
    ]) {
      const changed = toolchains();
      changed.labs[name] = changed.labs[name].replace(expression, replacement);
      assert.throws(() => checkToolchains(changed), /GOTOOLCHAIN стенда/);
    }
  }
});
test("HIGH/CRITICAL в production-зависимостях нельзя пропустить или подавить", () => {
  for (const suppress of [false, true]) {
    const changed = structuredClone(workflows);
    if (suppress) changed.ci.jobs.frontend.steps.find(step => step.run === "pnpm audit --prod --audit-level high")["continue-on-error"] = true;
    else changed.ci.jobs.frontend.steps = changed.ci.jobs.frontend.steps.filter(step => step.run !== "pnpm audit --prod --audit-level high");
    assert.throws(() => validateWorkflows(changed, files), /production-зависимостей|подавлять/);
  }
});

test("CI соответствует реальной структуре репозитория", () => checkWorkflows());
test("пропущенный CLI-модуль останавливает проверку", () => {
  const changed = structuredClone(workflows);
  changed["go-ci"].jobs.lint.strategy.matrix.module.pop();
  assert.throws(() => validateWorkflows(changed, files), /Go-модулей/);
});
test("нельзя публиковать образы из PR", () => {
  const changed = structuredClone(workflows);
  changed.ci.jobs.publish.if = "always()";
  assert.throws(() => validateWorkflows(changed, files), /push в main/);
});
test("восстановление PostgreSQL нельзя отключить или заменить другим шагом", () => {
 for (const change of ["delete", "skip", "replace"]) {
  const changed = structuredClone(workflows);
  const steps = changed.ci.jobs.deployments.steps;
  const step = steps.find((item) => item.run === "node scripts/database-recovery.mjs");
  if (change === "delete") steps.splice(steps.indexOf(step), 1);
  if (change === "skip") step.if = "false";
  if (change === "replace") step.run = "echo skipped";
  assert.throws(() => validateWorkflows(changed, files), /восстановление PostgreSQL/);
 }
});

test("проверку конфигурации PostgreSQL нельзя отключить", () => {
  for (const command of ["node --test scripts/postgres-version.test.mjs", "node scripts/check-workflows.mjs"]) {
    for (const change of ["delete", "skip", "job"]) {
      const changed = structuredClone(workflows);
      const job = changed.ci.jobs["dependency-configuration"];
      const index = job.steps.findIndex(step => step.run === command);
      if (change === "delete") job.steps.splice(index, 1);
      if (change === "skip") job.steps[index].if = "false";
      if (change === "job") job.if = "false";
      assert.throws(() => validateWorkflows(changed, files), /конфигурации PostgreSQL/);
    }
  }
});

test("новый Dockerfile должен проверяться и публиковаться", () => {
  assert.throws(() => validateWorkflows(workflows, [...files, "tools/Dockerfile"]), /Docker-образов/);
});
test("ошибки unit-тестов нельзя подавить", () => {
  const changed = structuredClone(workflows);
  changed["go-ci"].jobs["unit-tests"]["continue-on-error"] = true;
  assert.throws(() => validateWorkflows(changed, files), /подавлять/);
});
test("публикация требует прохождения frontend", () => {
  const changed = structuredClone(workflows);
  changed.ci.jobs.publish.needs = changed.ci.jobs.publish.needs.filter((name) => name !== "frontend");
  assert.throws(() => validateWorkflows(changed, files), /перед публикацией/);
});

test("публикация требует сквозного теста настоящих сервисов", () => {
  const changed = structuredClone(workflows);
  changed.ci.jobs.publish.needs = changed.ci.jobs.publish.needs.filter(name => name !== "stack-smoke");
  assert.throws(() => validateWorkflows(changed, files), /перед публикацией/);
});
test("сквозную проверку нельзя заменить условным пропуском или другим шагом", () => {
  for (const change of [
    job => {job.if = "false";},
    job => {job.steps = job.steps.filter(step => step.run !== "node scripts/stack-smoke.mjs");},
  ]) {
    const changed = structuredClone(workflows);
    change(changed.ci.jobs["stack-smoke"]);
    assert.throws(() => validateWorkflows(changed, files), /настоящего стека/);
  }
});

test("диагностика восстановления сохраняется при сбое без временных credentials", () => {
  for (const change of ["remove", "condition", "path"]) {
    const changed = structuredClone(workflows);
    const steps = changed.ci.jobs.deployments.steps;
    const step = steps.find(step => step.with?.name === "database-recovery-results");
    if (change === "remove") steps.splice(steps.indexOf(step), 1);
    if (change === "condition") step.if = "success()";
    if (change === "path") step.with.path = "tmp";
    assert.throws(() => validateWorkflows(changed, files), /отчёты восстановления/);
  }
  const changed = structuredClone(workflows);
  changed.ci.jobs.deployments.steps.find(step => step.run === "node --test scripts/database-recovery-support.test.mjs").if = "false";
  assert.throws(() => validateWorkflows(changed, files), /регрессии готовности/);
});
