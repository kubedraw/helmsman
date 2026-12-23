export const testPostgresImage = "postgres:19-alpine";

export function postgresMajor(image) {
  const match = typeof image === "string" && image.match(/^postgres:([1-9]\d*)(?:\.\d+(?:\.\d+)?)?-alpine(?:\d+\.\d+)?(?:@sha256:[a-f0-9]{64})?$/);
  if (!match) throw new Error("PostgreSQL: требуется официальный postgres:<version>-alpine с закреплённой major");
  const major = Number(match[1]);
  if (!Number.isSafeInteger(major)) throw new Error("PostgreSQL: некорректная major");
  return major;
}

export function validatePostgresVersions(composeImage, integrationImage, labImage = testPostgresImage) {
  const major = postgresMajor(composeImage);
  for (const [name, image] of [["CI integration", integrationImage], ["backup/restore и Keycloak", labImage]]) {
    if (postgresMajor(image) !== major) throw new Error("PostgreSQL: " + name + " должен использовать ту же major, что Compose");
  }
  return major;
}

export function validatePostgresServerVersion(value, image = testPostgresImage) {
  const raw = typeof value === "string" ? value.trim() : "";
  const version = Number(raw);
  if (!/^[1-9]\d{5,}$/.test(raw) || !Number.isSafeInteger(version) || Math.floor(version / 10000) !== postgresMajor(image)) {
    throw new Error("PostgreSQL: фактическая версия сервера не соответствует образу стенда");
  }
  return version;
}
