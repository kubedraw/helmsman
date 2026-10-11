import type { components } from "./api.generated"
import { clearToken, getToken } from "./auth"
import { requestJSON } from "./http"
export type APIToken = components["schemas"]["APITokenMetadata"]
const credentials = () => ({ token: getToken(), onUnauthorized: clearToken })
export async function listAPITokens(): Promise<APIToken[]> {
 return (await requestJSON<components["schemas"]["APITokenList"]>("/api/v1/auth/tokens", credentials())).items
}
export function createAPIToken(name: string, scopes: string[], expires_at: string) {
 return requestJSON<components["schemas"]["CreatedAPIToken"]>("/api/v1/auth/tokens", {
  ...credentials(), method: "POST", body: JSON.stringify({ name, scopes, expires_at }),
 })
}
export function revokeAPIToken(id: string) {
 return requestJSON<void>("/api/v1/auth/tokens/{id}", { ...credentials(), method: "DELETE", pathParams: { id } })
}
