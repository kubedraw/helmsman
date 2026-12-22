import fs from "node:fs";
import path from "node:path";
import { createRequire } from "node:module";
import { fileURLToPath } from "node:url";

const require = createRequire(new URL("../frontend/package.json", import.meta.url));
const { parseDocument } = require("yaml");
const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");

function filesUnder(directory, prefix = "") {
  return fs.readdirSync(directory, { withFileTypes: true }).flatMap((entry) => {
    if (["node_modules", ".git", ".next", "tmp", "vendor", ".terraform"].includes(entry.name)) return [];
    const relative = path.posix.join(prefix, entry.name);
    return entry.isDirectory()
      ? filesUnder(path.join(directory, entry.name), relative)
      : [relative];
  });
}

export function validateDependencies(config, files) {
  if (config?.version !== 2 || !Array.isArray(config.updates)) {
    throw new Error("Dependabot: требуется version: 2 и список updates");
  }
  const expected = new Map([
    ["github-actions", new Set(["/"])],
    ["gomod", new Set(files.filter((name) => name.endsWith("/go.mod")).map((name) => "/" + path.posix.dirname(name)))],
    ["npm", new Set(["/frontend"])],
    ["docker", new Set(files.filter((name) => /^Dockerfile(?:[.].*)?$/.test(path.posix.basename(name))).map((name) => "/" + path.posix.dirname(name)))],
    ["docker-compose", new Set(["/deployments/docker-compose"])],
    ["terraform", new Set(files.filter((name) => name.endsWith(".tf")).map((name) => "/" + path.posix.dirname(name)))],
  ]);
  const seen = new Map();
  for (const update of config.updates) {
    const ecosystem = update["package-ecosystem"];
    if (!expected.has(ecosystem) || seen.has(ecosystem)) {
      throw new Error("Dependabot: неизвестная или повторная экосистема: " + ecosystem);
    }
    const directories = update.directories ?? [update.directory];
    if (update.directories && update.directory) throw new Error("Dependabot: directory и directories взаимно исключаются");
    if (!Array.isArray(directories) || directories.some((value) => typeof value !== "string" || !value.startsWith("/")) ||
        new Set(directories).size !== directories.length) throw new Error("Dependabot: некорректные directories");
    if (update.schedule?.interval !== "weekly") throw new Error("Dependabot: требуется еженедельная проверка");
    const ignored = update.ignore === undefined ? [] : update.ignore;
    const validIgnore = Array.isArray(ignored) && (ignored.length === 0 || (
      ecosystem === "docker" && ignored.length === 1 && ignored[0] &&
      Object.keys(ignored[0]).sort().join(",") === "dependency-name,versions" &&
      ignored[0]["dependency-name"] === "node" && JSON.stringify(ignored[0].versions) === '["~> 25.0"]'
    ));
    if (!validIgnore) {
      throw new Error("Dependabot: нельзя скрывать patch/minor или поддерживаемые major; допустимо только исключение Docker node ~> 25.0");
    }
    const groups = Object.values(update.groups ?? {});
    if (groups.length !== 1 || JSON.stringify(groups[0].patterns) !== '["*"]' ||
        JSON.stringify([...(groups[0]["update-types"] ?? [])].sort()) !== '["minor","patch"]' ||
        groups[0]["applies-to"] === "security-updates") {
      throw new Error("Dependabot: все patch/minor должны быть в одной группе, major — отдельными PR");
    }
    seen.set(ecosystem, new Set(directories));
  }
  for (const [ecosystem, directories] of expected) {
    const actual = seen.get(ecosystem);
    if (!actual || directories.size !== actual.size || [...directories].some((directory) => !actual.has(directory))) {
      throw new Error("Dependabot: неполное покрытие манифестов " + ecosystem + ": " + [...directories].join(", "));
    }
  }
}

export function checkRepository(directory = root) {
  const document = parseDocument(fs.readFileSync(path.join(directory, ".github/dependabot.yml"), "utf8"), { uniqueKeys: true });
  if (document.errors.length) throw new Error(document.errors.map((error) => error.message).join("\n"));
  validateDependencies(document.toJS(), filesUnder(directory));
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  checkRepository();
  console.log("Dependabot: все манифесты покрыты, patch/minor сгруппированы");
}
