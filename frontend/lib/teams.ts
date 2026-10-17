import type { components } from "./api.generated"
import { getToken, clearToken } from "./auth.ts"
import { requestJSON } from "./http.ts"
export type Team = components["schemas"]["Team"]
export type TeamMember = components["schemas"]["TeamMember"]
const auth = () => ({ token: getToken(), onUnauthorized: clearToken })
export const listTeams = () => requestJSON<Team[]>("/api/v1/teams", auth())
export const createTeam = (name: string) => requestJSON<Team>("/api/v1/teams", { ...auth(), method: "POST", body: JSON.stringify({ name }) })
export const listMembers = (id: string) => requestJSON<TeamMember[]>("/api/v1/teams/{id}/members", { ...auth(), pathParams: { id } })
export const changeMember = (id: string, email: string, role: string, remove = false) => requestJSON<void>("/api/v1/teams/{id}/members", {
  ...auth(), pathParams: { id }, method: remove ? "DELETE" : "PUT", body: JSON.stringify({ email, role }),
})
