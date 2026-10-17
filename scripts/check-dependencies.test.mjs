import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import { createRequire } from "node:module";
import { checkRepository, validateDependencies } from "./check-dependencies.mjs";

const require = createRequire(new URL("../frontend/package.json", import.meta.url));
const { parse } = require("yaml");
const config = parse(fs.readFileSync(new URL("../.github/dependabot.yml", import.meta.url), "utf8"));
const manifests = config.updates.flatMap((update) =>
  (update.directories ?? [update.directory]).map((directory) => {
    const name = { gomod: "go.mod", docker: "Dockerfile", terraform: "main.tf" }[update["package-ecosystem"]];
    return name ? directory.slice(1) + "/" + name : "";
  }).filter(Boolean));

test("конфигурация покрывает реальные манифесты репозитория", () => checkRepository());
test("новый Go-модуль без обновлений останавливает CI", () => {
  assert.throws(() => validateDependencies(config, [...manifests, "backend/new-service/go.mod"]), /покрытие.*gomod/);
});
test("major нельзя включить в общую группу", () => {
  const changed = structuredClone(config);
  changed.updates[0].groups["patch-and-minor"]["update-types"].push("major");
  assert.throws(() => validateDependencies(changed, manifests), /major/);
});
test("один Dockerfile вне конфигурации обнаруживается", () => {
  assert.throws(() => validateDependencies(config, [...manifests, "tools/Dockerfile"]), /покрытие.*docker/);
});
test("запрет обновлений не может скрыть новые версии", () => {
  const changed = structuredClone(config);
  changed.updates[0].ignore = [{ "dependency-name": "*" }];
  assert.throws(() => validateDependencies(changed, manifests), /major/);
});
