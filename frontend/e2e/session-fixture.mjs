export function mockBrowserSession(role = "editor", email = "browser@example.com") {
 let active = true
 return async (route) => {
  const request = route.request(), path = new URL(request.url()).pathname
  if (path === "/api/v1/auth/providers") {
   await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ oidc: false }) })
   return true
  }
  if (path !== "/api/v1/auth/session") return false
  if (request.method() === "DELETE") {
   active = false
   await route.fulfill({ status: 204 })
  } else if (!active) {
   await route.fulfill({ status: 401, contentType: "application/json", body: JSON.stringify({ error: { code: "unauthorized", message: "Session ended" } }) })
  } else {
   await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({
    user: { id: "2b0abc58-1df2-4f5e-9f11-9a529ef2c023", email, role, expires_at: new Date(Date.now()+3600000).toISOString() },
    csrf_token: "c".repeat(43),
   }) })
  }
  return true
 }
}
