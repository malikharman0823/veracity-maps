import assert from "node:assert/strict"
import test from "node:test"

import { resolveActiveWorkspaceDataset, safeWorkspaceReturn } from "./workspaceNavigation.js"

test("accepts a local dataset workspace return", () => {
  assert.equal(
    safeWorkspaceReturn("/datasets/primary/workspace?view=database", "secondary"),
    "/datasets/primary/workspace?view=database",
  )
})

test("accepts the standalone workspace with its view query", () => {
  assert.equal(
    safeWorkspaceReturn("/workspace?view=map", "ds_1"),
    "/workspace?view=map",
  )
})

test("rejects external and unrelated returns", () => {
  const fallback = "/datasets/secondary/workspace?view=database"
  assert.equal(safeWorkspaceReturn("https://example.com/datasets/x/workspace", "secondary"), fallback)
  assert.equal(safeWorkspaceReturn("//example.com/datasets/x/workspace", "secondary"), fallback)
  assert.equal(safeWorkspaceReturn("/settings", "secondary"), fallback)
  assert.equal(safeWorkspaceReturn("/maps/map_123/edit", "secondary"), fallback)
})

test("the root editor activates the georeferenced dataset before the previous primary", () => {
  assert.equal(resolveActiveWorkspaceDataset(undefined, "ds_new", "ds_old"), "ds_new")
  assert.equal(resolveActiveWorkspaceDataset(undefined, undefined, "ds_old"), "ds_old")
  assert.equal(resolveActiveWorkspaceDataset(undefined, undefined, ""), null)
})

test("an explicit dataset workspace retains its primary after georeferencing a member", () => {
  assert.equal(resolveActiveWorkspaceDataset("ds_primary", "ds_member", "ds_old"), "ds_primary")
})
