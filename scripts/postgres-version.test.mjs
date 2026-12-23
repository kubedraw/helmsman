import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { readWorkflows } from "./check-workflows.mjs";
import { postgresMajor, testPostgresImage, validatePostgresVersions, validatePostgresServerVersion } from "./postgres-version.mjs";

const require = createRequire(new URL("../frontend/package.json", import.meta.url));
const { parseDocument } = require("yaml");
const document = parseDocument(readFileSync(new URL("../deployments/docker-compose/docker-compose.yml", import.meta.url), "utf8"), { uniqueKeys: true });
assert.deepEqual(document.errors, []);
const composeImage = document.toJS().services.postgres.image;
const integrationService = readWorkflows()["go-ci"].jobs["integration-tests"].services.postgres;
const integrationImage = integrationService.image;

test("Compose, интеграционные тесты, backup/restore и Keycloak используют PostgreSQL 19", () => {
  assert.equal(validatePostgresVersions(composeImage, integrationImage), 19);
});

test("отдельное обновление каждой из трёх major отклоняется", () => {
  const images = [composeImage, integrationImage, testPostgresImage];
  for (let index = 0; index < images.length; index++) {
    const changed = [...images];
    changed[index] = "postgres:20-alpine";
    assert.throws(() => validatePostgresVersions(...changed), /ту же major/);
  }
  assert.equal(validatePostgresVersions(...Array(3).fill("postgres:20-alpine")), 20);
});

test("patch, Alpine version и digest разрешены внутри одной major", () => {
  assert.equal(validatePostgresVersions("postgres:19.1-alpine", "postgres:19-alpine3.23", "postgres:19-alpine@sha256:" + "a".repeat(64)), 19);
});

test("плавающие, отсутствующие и некорректные образы отклоняются в каждой позиции", () => {
  for (const image of [undefined, null, 19, "postgres", "postgres:latest", "postgres:alpine", "postgres:19", "other:19-alpine", "postgres:19-alpine@sha256:bad", "postgres:19-alpine-extra"]) {
    assert.throws(() => postgresMajor(image), /PostgreSQL/);
    for (let index = 0; index < 3; index++) {
      const images = Array(3).fill(testPostgresImage);
      images[index] = image;
      // An omitted lab image intentionally uses the configured default.
      if (index === 2 && image === undefined) continue;
      assert.throws(() => validatePostgresVersions(...images), /PostgreSQL/);
    }
  }
});

test("Compose и Go CI ожидают готовность PostgreSQL по TCP", () => {
  assert.match(document.toJS().services.postgres.healthcheck.test[1], /\bpg_isready -h 127\.0\.0\.1\b/);
  assert.match(integrationService.options, /--health-cmd "pg_isready -h 127\.0\.0\.1\b/);
});

test("отчёт использует проверенный server_version_num и отклоняет другую major", () => {
  assert.equal(validatePostgresServerVersion("190000\n"), 190000);
  assert.equal(validatePostgresServerVersion("190001"), 190001);
  for (const value of ["180006", "200000", "19.1", "190000x", "", undefined, "Infinity", "9007199254740993"]) {
    assert.throws(() => validatePostgresServerVersion(value), /фактическая версия/);
  }
  assert.equal(validatePostgresServerVersion("200000", "postgres:20-alpine"), 200000);
});
