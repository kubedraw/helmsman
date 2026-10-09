import { readFileSync, writeFileSync } from "node:fs"
import openapiTS, { astToString } from "openapi-typescript"

const specification = new URL("../../backend/shared/api/openapi.yaml", import.meta.url)
const output = new URL("../lib/api.generated.ts", import.meta.url)
const ast = await openapiTS(specification)
const source = "// Generated from backend/shared/api/openapi.yaml. Do not edit.\n" + astToString(ast)

if (process.argv.includes("--check")) {
  const actual = readFileSync(output, "utf8").replace(/\r\n/g, "\n")
  if (actual !== source) {
    console.error("API types are stale. Run pnpm api:generate.")
    process.exitCode = 1
  }
} else {
  writeFileSync(output, source)
}
