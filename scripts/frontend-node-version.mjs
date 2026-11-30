export function validateFrontendNodeVersions(dockerfile, pkg, workflows) {
  const stages = [...dockerfile.matchAll(/^\s*FROM\s+(\S+)(?:\s+AS\s+(\S+))?\s*$/gim)];
  const builder = stages.find(stage => stage[2]?.toLowerCase() === "builder")?.[1]?.split("@")[0];
  const runtime = stages.at(-1)?.[1]?.split("@")[0];
  const buildMajor = builder?.match(/^node:(\d+)(?:[.-].*)?$/)?.[1];
  const runtimeMajor = runtime?.match(/^gcr\.io\/distroless\/nodejs(\d+)-.*:nonroot$/)?.[1];
  if (!buildMajor || !runtimeMajor || buildMajor !== runtimeMajor) {
    throw new Error("Frontend builder и nonroot runtime должны использовать одну major-версию Node.js");
  }
  if (pkg) {
    if (pkg.engines?.node !== buildMajor + ".x") throw new Error("Frontend engines.node должен ограничиваться major-версией runtime");
    const typesMajor = pkg.devDependencies?.["@types/node"]?.match(/^(?:\^|~)?(\d+)(?:\.\d+){0,2}$/)?.[1];
    if (typesMajor !== buildMajor) throw new Error("Frontend @types/node должен совпадать с major-версией runtime");
  }
  for (const [workflowName, workflow] of Object.entries(workflows ?? {})) {
    for (const [jobName, job] of Object.entries(workflow.jobs)) {
      for (const step of job.steps ?? []) {
        if (!step.uses?.startsWith("actions/setup-node@")) continue;
        const version = String(step.with?.["node-version"] ?? "");
        const match = version.match(/^(\d+)(?:\.x|\.\d+(?:\.\d+)?)?$/);
        if (match?.[1] !== buildMajor) throw new Error("CI setup-node должен совпадать с frontend runtime: " + workflowName + "/" + jobName);
      }
    }
  }
  return Number(buildMajor);
}
