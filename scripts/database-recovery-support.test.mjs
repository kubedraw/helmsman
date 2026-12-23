import test from "node:test";
import assert from "node:assert/strict";
import { waitForPostgres, recoveryDiagnostics } from "./database-recovery-support.mjs";

test("socket-only initdb не считается готовым PostgreSQL: ожидание продолжается до TCP", async () => {
  for (const databaseName of ["helmsman_recovery_source", "helmsman_test"]) {
    let time = 0, calls = 0;
    await waitForPostgres(async (args, options) => {
      assert.equal(args[1], "owned-db");
      assert.equal(args[2], "pg_isready");
      assert.equal(args[args.indexOf("-d") + 1], databaseName);
      assert.equal(options.allowFailure, true);
      calls++;
      const usesTCP = args.includes("-h") && args[args.indexOf("-h") + 1] === "127.0.0.1";
      return { code: !usesTCP || time >= 2000 ? 0 : 1 };
    }, "owned-db", { databaseName, now: () => time, delay: async ms => { time += ms; } });
    assert.equal(calls, 3);
    assert.equal(time, 2000);
  }
});

test("недоступная БД ограничена таймаутом, ошибки Docker сохраняются", async () => {
  let time = 0;
  await assert.rejects(waitForPostgres(async () => ({ code: 1 }), "owned-db", {
    databaseName: "helmsman_test", timeoutMs: 1500, now: () => time, delay: async ms => { time += ms; },
  }), /did not become ready/);
  assert.equal(time, 1500);
  const failure = new Error("Docker is unavailable");
  await assert.rejects(waitForPostgres(async () => { throw failure; }, "owned-db", { databaseName: "helmsman_test" }), error => error === failure);
});

test("отмена прекращает ожидание без новых запросов Docker", async () => {
  const controller = new AbortController();
  let calls = 0;
  await assert.rejects(waitForPostgres(async (_args, options) => {
    assert.equal(options.signal, controller.signal);
    calls++;
    return { code: 1 };
  }, "owned-db", { databaseName: "helmsman_test", signal: controller.signal, delay: async () => controller.abort() }), { name: "AbortError" });
  assert.equal(calls, 1);
});

test("диагностика сохраняет причину сбоя без пароля и credentials URL", () => {
  const text = recoveryDiagnostics({ code: 1,
    stdout: "postgres://user:other-password@owned-db/test\n",
    stderr: "createdb: connection refused; fixture-password\npostgresql://user:another@owned-db/test",
  }, ["fixture-password"]);
  assert.match(text, /exit=1/);
  assert.match(text, /createdb: connection refused/);
  for (const secret of ["fixture-password", "other-password", "user:another"]) assert.ok(!text.includes(secret));
  const bounded = recoveryDiagnostics({ code: 1, stdout: "x".repeat(65530) + "boundary-secret", stderr: "" }, ["boundary-secret"]);
  assert.ok(!bounded.includes("boundary"));
  assert.ok(bounded.length <= 65544);
});
