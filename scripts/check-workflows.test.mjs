import test from "node:test";
import assert from "node:assert/strict";
import { checkWorkflows, readWorkflows, validateWorkflows } from "./check-workflows.mjs";
const workflows = readWorkflows();
const files = [
  ...workflows["go-ci"].jobs.lint.strategy.matrix.module.map((name) => name + "/go.mod"),
  ...workflows.ci.jobs.containers.strategy.matrix.dockerfile,
];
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
