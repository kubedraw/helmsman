const { test } = require("node:test")
const assert = require("node:assert/strict")
const { userFromToken, clearToken, setToken, getToken, getServerToken, subscribeToken, AUTH_CLEARED_EVENT } = require("./auth.ts")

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


test("session snapshots are safe during server rendering", () => {
  assert.equal(getToken(), null)
  assert.equal(getServerToken(), undefined)
  const unsubscribe = subscribeToken(() => assert.fail("server subscriptions must not notify"))
  unsubscribe()
  clearToken()
})

test("session subscription follows login, logout and changes from another tab", () => {
  const oldWindow = global.window
  const oldStorage = global.localStorage
  const values = new Map()
  global.window = new EventTarget()
  global.localStorage = {
    getItem: (key) => values.get(key) ?? null,
    setItem: (key, value) => values.set(key, value),
    removeItem: (key) => values.delete(key),
  }
  const snapshots = []
  const unsubscribe = subscribeToken(() => snapshots.push(getToken()))
  const storageEvent = (key) => {
    const event = new Event("storage")
    Object.defineProperty(event, "key", { value: key })
    window.dispatchEvent(event)
  }
  try {
    assert.equal(getToken(), null)
    setToken("first")
    assert.equal(getToken(), "first")
    assert.equal(getToken(), getToken(), "the snapshot must be stable between changes")
    storageEvent("unrelated")
    assert.deepEqual(snapshots, ["first"])

    values.set("helmsman_token", "another-tab")
    storageEvent("helmsman_token")
    values.clear()
    storageEvent(null)
    setToken("second")
    clearToken()
    assert.deepEqual(snapshots, ["first", "another-tab", null, "second", null])

    unsubscribe()
    setToken("after-unsubscribe")
    clearToken()
    storageEvent("helmsman_token")
    assert.equal(snapshots.length, 5, "all event listeners must be removed")
  } finally {
    unsubscribe()
    global.window = oldWindow
    global.localStorage = oldStorage
  }
})
