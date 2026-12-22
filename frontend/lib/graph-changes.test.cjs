const { test } = require("node:test")
const assert = require("node:assert/strict")
const { NodeChangeset, EdgeChangeset } = require("@xyflow/react")
const { applyGraphNodeChanges, applyGraphEdgeChanges } = require("./graph-changes.ts")

function node(id) {
  return { id, position: { x: 10, y: 20 }, data: { kind: "worker", label: id, config: { cpu: 4 }, status: "idle" } }
}
const edge = { id: "link", source: "one", target: "two" }

test("редактор применяет перемещение, добавление, замену и удаление узлов через changeset", () => {
  const nodes = [node("one"), node("two"), node("three")]
  const original = structuredClone(nodes)
  const changes = new NodeChangeset([
    { type: "position", id: "one", position: { x: 50, y: 60 }, dragging: true },
    { type: "remove", id: "two" },
    { type: "replace", id: "three", item: { ...node("three"), data: { ...node("three").data, label: "changed" } } },
    { type: "add", item: node("four") },
  ])
  const result = applyGraphNodeChanges(changes, nodes, true)
  assert.deepEqual(result.map(node => node.id), ["one", "three", "four"])
  assert.deepEqual(result[0].position, { x: 50, y: 60 })
  assert.equal(result[0].dragging, true)
  assert.equal(result[1].data.label, "changed")
  assert.deepEqual(nodes, original)
})

test("просмотр и выполнение допускают только выделение и измерение узлов", () => {
  const nodes = [node("one"), node("two")]
  const original = structuredClone(nodes)
  const changes = new NodeChangeset([
    { type: "position", id: "one", position: { x: 900, y: 900 } },
    { type: "select", id: "one", selected: true },
    { type: "dimensions", id: "one", dimensions: { width: 120, height: 80 } },
    { type: "remove", id: "two" },
    { type: "replace", id: "two", item: node("forged") },
    { type: "add", item: node("three") },
  ])
  const queued = changes.toArray()
  const result = applyGraphNodeChanges(changes, nodes, false)
  assert.deepEqual(result.map(node => node.id), ["one", "two"])
  assert.deepEqual(result[0].position, nodes[0].position)
  assert.equal(result[0].selected, true)
  assert.deepEqual(result[0].measured, { width: 120, height: 80 })
  assert.deepEqual(result[1].data, nodes[1].data)
  assert.deepEqual(changes.toArray(), queued)
  assert.deepEqual(nodes, original)
})

test("редактор применяет добавление, замену и удаление связей", () => {
  const edges = [edge, { ...edge, id: "replace" }]
  const changes = new EdgeChangeset([
    { type: "remove", id: "link" },
    { type: "replace", id: "replace", item: { ...edge, id: "replace", label: "updated" } },
    { type: "add", item: { ...edge, id: "new" } },
  ])
  const result = applyGraphEdgeChanges(changes, edges, true)
  assert.deepEqual(result.map(edge => edge.id), ["replace", "new"])
  assert.equal(result[0].label, "updated")
  assert.equal(edges.length, 2)
})

test("просмотр и выполнение допускают выделение связей, сохраняя исходный changeset", () => {
  const edges = [edge]
  const changes = new EdgeChangeset([
    { type: "remove", id: "link" },
    { type: "select", id: "link", selected: true },
    { type: "replace", id: "link", item: { ...edge, target: "forged" } },
    { type: "add", item: { ...edge, id: "new" } },
  ])
  const queued = changes.toArray()
  assert.deepEqual(applyGraphEdgeChanges(changes, edges, false), [{ ...edge, selected: true }])
  assert.deepEqual(edges, [edge])
  assert.deepEqual(changes.toArray(), queued)
})
