import test from "node:test";
import assert from "node:assert/strict";
import { checkWorkflows, readWorkflows, validateWorkflows } from "./check-workflows.mjs";
const workflows = readWorkflows();
const files = [
  ...workflows["go-ci"].jobs.lint.strategy.matrix.module.map((name) => name + "/go.mod"),
  ...workflows.ci.jobs.containers.strategy.matrix.dockerfile,
];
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
