import { setTimeout } from "node:timers/promises";

export async function waitForRecoveryPostgres(command, database, {
  signal, timeoutMs = 60000, now = Date.now,
  delay = ms => setTimeout(ms, undefined, { signal }),
} = {}) {
  const deadline = now() + timeoutMs;
  for (;;) {
    signal?.throwIfAborted();
    // The image entrypoint starts a socket-only server during initdb, then stops it.
    const ready = await command(["exec", database, "pg_isready", "-h", "127.0.0.1", "-U", "helmsman_test", "-d", "helmsman_recovery_source"], { allowFailure: true, signal });
    if (ready.code === 0) return;
    if (now() >= deadline) throw new Error("Disposable PostgreSQL did not become ready");
    await delay(Math.min(1000, deadline - now()));
  }
}

export function recoveryDiagnostics(result, secrets) {
  let text = result.stdout + result.stderr;
  for (const secret of secrets) {
    if (secret) text = text.replaceAll(secret, "[redacted]");
  }
  text = text.replace(/(postgres(?:ql)?:\/\/)[^\s@]+@/g, "$1[redacted]@");
  return "exit=" + result.code + "\n" + text.slice(0, 65536) + "\n";
}
