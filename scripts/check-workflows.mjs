import fs from "node:fs";
import { validatePostgresVersions } from "./postgres-version.mjs";
import { validateFrontendNodeVersions } from "./frontend-node-version.mjs";
import path from "node:path";
import { createRequire } from "node:module";
import { fileURLToPath } from "node:url";
const require = createRequire(new URL("../frontend/package.json", import.meta.url));
const { parseDocument } = require("yaml");
const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");

export function readWorkflows(directory = root) {
  return Object.fromEntries(["ci", "go-ci", "docker-publish"].map((name) => {
    const document = parseDocument(fs.readFileSync(path.join(directory, ".github/workflows/" + name + ".yml"), "utf8"), { uniqueKeys: true });
    if (document.errors.length) throw new Error(document.errors.map((error) => error.message).join("\n"));
    return [name, document.toJS()];
  }));
}
function collect(directory, prefix = "") {
  return fs.readdirSync(directory, { withFileTypes: true }).flatMap((entry) => {
    if (["node_modules", ".git", "tmp", ".next", ".terraform", "vendor"].includes(entry.name)) return [];
    const name = path.posix.join(prefix, entry.name);
    return entry.isDirectory() ? collect(path.join(directory, entry.name), name) : [name];
  });
}
function same(actual, expected, label) {
  if (!Array.isArray(actual) || new Set(actual).size !== actual.length ||
      [...actual].sort().join("\n") !== [...expected].sort().join("\n")) throw new Error("CI: неполное покрытие " + label);
}
export function validateWorkflows(workflows, files) {
  const ci = workflows.ci;
  const go = workflows["go-ci"];
  const docker = workflows["docker-publish"];
  if (ci.jobs.go?.uses !== "./.github/workflows/go-ci.yml" ||
      ci.jobs.publish?.uses !== "./.github/workflows/docker-publish.yml") throw new Error("CI: оба общих workflow должны вызываться");
  if (ci.on?.pull_request === undefined || ci.on.pull_request?.branches) throw new Error("CI: проверки должны работать для PR во все ветки");
  const publish = ci.jobs.publish;
  if (publish.if !== "github.event_name == 'push' && github.ref == 'refs/heads/main'") {
    throw new Error("CI: публикация разрешена только при push в main");
  }
  same(publish.needs, ["go", "frontend", "stack-smoke", "containers", "deployments", "terraform", "dependency-configuration"], "проверок перед публикацией");
  const smoke = ci.jobs["stack-smoke"];
  if (!smoke || smoke.if || !(smoke.steps ?? []).some(step => step.run === "node scripts/stack-smoke.mjs")) throw new Error("CI: требуется сквозная проверка настоящего стека");
  const dockerfiles = files.filter((name) => /^Dockerfile(?:[.].*)?$/.test(path.posix.basename(name)));
  same(publish.strategy.matrix.include.map((item) => item.dockerfile), dockerfiles, "Docker-образов");
  same(ci.jobs.containers.strategy.matrix.dockerfile, dockerfiles, "сборки контейнеров");
  const names = publish.strategy.matrix.include.map((item) => item.service);
  if (new Set(names).size !== names.length || !publish.with["image-name"].includes("matrix.service")) {
    throw new Error("CI: каждому сервису требуется отдельное имя образа");
  }
  same(go.jobs.lint.strategy.matrix.module, files.filter((name) => name.endsWith("/go.mod")).map(path.posix.dirname), "Go-модулей");
  for (const name of ["vet", "lint", "unit-tests", "integration-tests", "trivy-filesystem-scan", "govulncheck", "secret-detection"]) {
    if (!go.jobs[name]) throw new Error("CI: отсутствует проверка " + name);
  }
  if (!ci.jobs.go.with.integration || !ci.jobs.go.with["secret-scan"] || !ci.jobs.go.with["block-on-vulnerabilities"]) {
    throw new Error("CI: обязательные Go проверки должны быть включены");
  }
  if (!go.jobs["integration-tests"].env?.HELMSMAN_TEST_DATABASE_URL) throw new Error("CI: integration требует PostgreSQL");
  if (!(ci.jobs.frontend.steps ?? []).some(step => step.run === "pnpm audit --prod --audit-level high")) {
    throw new Error("CI: нужна проверка production-зависимостей frontend");
  }
  for (const workflow of Object.values(workflows)) {
    if (workflow.permissions?.contents !== "read") throw new Error("CI: нужны минимальные разрешения");
    for (const [name, job] of Object.entries(workflow.jobs)) {
      if (name !== "govulncheck" && job["continue-on-error"]) throw new Error("CI: ошибки тестов нельзя подавлять");
      for (const step of job.steps ?? []) {
        if (step["continue-on-error"]) throw new Error("CI: ошибки шагов нельзя подавлять");
        if (step.uses && !step.uses.startsWith("./") && !/@[a-f0-9]{40}$/.test(step.uses)) throw new Error("CI: action должен быть закреплён SHA");
      }
    }
  }
  const recovery = ci.jobs.deployments.steps.filter((step) => step.run === "node scripts/database-recovery.mjs");
  if (recovery.length !== 1 || recovery[0].if || recovery[0]["continue-on-error"] || ci.jobs.deployments.if) {
    throw new Error("CI: восстановление PostgreSQL должно проверяться без пропусков");
  }
  const diagnostics = ci.jobs.deployments.steps.filter(step => step.uses?.startsWith("actions/upload-artifact@") && step.with?.name === "database-recovery-results");
  if (diagnostics.length !== 1 || diagnostics[0].if !== "always()" || diagnostics[0].with?.path !== "tmp/database-recovery-reports") {
    throw new Error("CI: отчёты восстановления должны сохраняться при ошибке без временных credentials");
  }
  const support = ci.jobs.deployments.steps.filter(step => step.run === "node --test scripts/database-recovery-support.test.mjs");
  if (support.length !== 1 || support[0].if) throw new Error("CI: регрессии готовности PostgreSQL должны проверяться без пропусков");
  const configuration = ci.jobs["dependency-configuration"];
  for (const command of ["node --test scripts/postgres-version.test.mjs", "node scripts/check-workflows.mjs"]) {
    const steps = configuration?.steps?.filter(step => step.run === command) ?? [];
    if (configuration?.if || steps.length !== 1 || steps[0].if) {
      throw new Error("CI: проверка конфигурации PostgreSQL должна выполняться без пропусков");
    }
  }
  if (docker.jobs.build.permissions?.packages !== "write" || !docker.jobs.scan) throw new Error("CI: нужна публикация и проверка образа");
}
export function validateGoToolchains(workflows, dockerfiles, labs, modules = {}) {
  let version;
  for (const [name, source] of Object.entries(dockerfiles)) {
    for (const header of source.match(/^FROM\s+golang:\S+/gm) ?? []) {
      const current = header.match(/^FROM\s+golang:(\d+\.\d+\.\d+)(?:$|[-@])/i)?.[1];
      if (!current || (version && current !== version)) throw new Error("CI: несогласованная версия Go в Docker builder " + name);
      version = current;
    }
  }
  if (!version) throw new Error("CI: отсутствует закреплённый Go Docker builder");
  for (const [name, source] of Object.entries(modules)) {
    if (source.match(/^toolchain go(\d+\.\d+\.\d+)$/m)?.[1] !== version) {
      throw new Error("CI: toolchain Go-модуля должен совпадать с Docker builder: " + name);
    }
  }
  for (const [workflowName, workflow] of Object.entries(workflows)) {
    for (const [jobName, job] of Object.entries(workflow.jobs)) {
      for (const step of job.steps ?? []) {
        if (step.uses?.startsWith("actions/setup-go@") && step.with?.["go-version"] !== version) {
          throw new Error("CI: setup-go должен совпадать с Go Docker builder: " + workflowName + "/" + jobName);
        }
      }
    }
  }
  for (const [name, source] of Object.entries(labs)) {
    for (const expression of [/\bgolang:(\d+\.\d+\.\d+)\b/g, /GOTOOLCHAIN=go(\d+\.\d+\.\d+)(?=$|[\s\\"'])/g]) {
      const matches = [...source.matchAll(expression)];
      if (matches.length !== 1 || matches[0][1] !== version) throw new Error("CI: образ Go и GOTOOLCHAIN стенда должны совпадать с Docker builder: " + name);
    }
  }
}
export function checkWorkflows() {
  const workflows = readWorkflows();
  const files = collect(root);
  validateWorkflows(workflows, files);
  const compose = parseDocument(fs.readFileSync(path.join(root, "deployments/docker-compose/docker-compose.yml"), "utf8"), { uniqueKeys: true });
  if (compose.errors.length) throw new Error(compose.errors.map(error => error.message).join("\n"));
  validatePostgresVersions(compose.toJS().services?.postgres?.image,
    workflows["go-ci"].jobs["integration-tests"].services?.postgres?.image);
  validateFrontendNodeVersions(fs.readFileSync(path.join(root, "frontend/Dockerfile"), "utf8"),
    JSON.parse(fs.readFileSync(path.join(root, "frontend/package.json"), "utf8")), workflows);
  const sources = names => Object.fromEntries(names.map(name => [name, fs.readFileSync(path.join(root, name), "utf8")]));
  validateGoToolchains(workflows,
    sources(files.filter(name => /^Dockerfile(?:[.].*)?$/.test(path.posix.basename(name)))),
    sources(["scripts/database-recovery.mjs", "scripts/keycloak-integration.mjs"]),
    sources(files.filter(name => name.endsWith("/go.mod"))));
}
if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  checkWorkflows();
  console.log("CI: workflows подключены, все модули и образы покрыты");
}
