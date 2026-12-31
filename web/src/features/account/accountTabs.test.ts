import assert from "node:assert/strict";
import { test } from "node:test";

import { accountTabFrom, movedToAssistants } from "./accountTabs.ts";

test("opens the tab the URL names", () => {
  assert.equal(accountTabFrom("notifications"), "notifications");
});

test("sends the old sessions link to the security tab", () => {
  assert.equal(accountTabFrom("sessions"), "security");
});

test("knows the old tabs that are now the AI assistants page", () => {
  assert.deepEqual(["ai", "api", "profile", null].map(movedToAssistants), [true, true, false, false]);
});

test("falls back to the profile for a missing or unknown tab", () => {
  assert.equal(accountTabFrom(null), "profile");
  assert.equal(accountTabFrom("billing"), "profile");
});
