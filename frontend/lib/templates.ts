import type { components } from "./api.generated"
import { getToken, clearToken } from "./auth.ts"
import { requestJSON } from "./http.ts"
export type SavedTemplate = components["schemas"]["SavedTemplate"]
export type SaveTemplateRequest = components["schemas"]["SaveTemplateRequest"]
const auth = () => ({ token: getToken(), onUnauthorized: clearToken })
export const listTemplates = () => requestJSON<SavedTemplate[]>("/api/v1/templates", auth())
export const getTemplate = (id: string) => requestJSON<SavedTemplate>("/api/v1/templates/{id}", { ...auth(), pathParams: { id } })
export const saveTemplate = (request: SaveTemplateRequest, id?: string) => requestJSON<SavedTemplate>(
  id ? "/api/v1/templates/{id}" : "/api/v1/templates", { ...auth(), method: id ? "PUT" : "POST", pathParams: { id: id ?? "" }, body: JSON.stringify(request) })
export const deleteTemplate = (id: string) => requestJSON<void>("/api/v1/templates/{id}", { ...auth(), method: "DELETE", pathParams: { id } })
