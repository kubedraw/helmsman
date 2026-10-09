const { test } = require("node:test")
const assert = require("node:assert/strict")
const { userFromToken, clearToken, AUTH_CLEARED_EVENT } = require("./auth.ts")

const id = "2b0abc58-1df2-4f5e-9f11-9a529ef2c023"
function token(overrides = {}) {
  const now = Math.floor(Date.now() / 1000)
  const claims = { user_id: id, sub: id, email: "user@example.com", role: "viewer", iat: now - 10, exp: now + 60, ...overrides }
  return "header." + Buffer.from(JSON.stringify(claims)).toString("base64url") + ".signature"
}

test("UI accepts known roles and valid session deadlines", () => {
  for (const role of ["viewer", "editor", "admin"]) {
    const user = userFromToken(token({ role }))
    assert.equal(user.id, id)
    assert.equal(user.role, role)
    assert.ok(user.expiresAt > Date.now())
  }
})

test("UI rejects expired, incomplete and malformed identities", () => {
  const now = Math.floor(Date.now() / 1000)
  for (const changes of [
    { exp: undefined }, { exp: now }, { exp: "later" }, { iat: undefined }, { iat: now + 60 },
    { sub: "other" }, { user_id: "all", sub: "all" }, { role: "superuser" }, { role: undefined }, { email: "" },
  ]) assert.equal(userFromToken(token(changes)), null)
  for (const value of ["", "x", "a.b.c", token() + ".extra"]) assert.equal(userFromToken(value), null)
})

test("UTF-8 email is decoded correctly", () => {
  assert.equal(userFromToken(token({ email: "пользователь@example.com" })).email, "пользователь@example.com")
})

test("clearing a session removes the token and notifies the UI", () => {
  const oldWindow = global.window
  const oldStorage = global.localStorage
  const removed = []
  const events = []
  global.window = { dispatchEvent: (event) => events.push(event.type) }
  global.localStorage = { removeItem: (key) => removed.push(key) }
  try {
    clearToken()
    assert.deepEqual(removed, ["helmsman_token"])
    assert.deepEqual(events, [AUTH_CLEARED_EVENT])
  } finally {
    global.window = oldWindow
    global.localStorage = oldStorage
  }
})
