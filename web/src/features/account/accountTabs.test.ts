import assert from "node:assert/strict";
import { test } from "node:test";

import { accountTabFrom } from "./accountTabs.ts";

test("opens the tab the URL names", () => {
  assert.equal(accountTabFrom("notifications"), "notifications");
});

test("sends the old sessions link to the security tab", () => {
  assert.equal(accountTabFrom("sessions"), "security");
});

test("sends the old API access link to the AI tab", () => {
  assert.equal(accountTabFrom("api"), "ai");
});

test("falls back to the profile for a missing or unknown tab", () => {
  assert.equal(accountTabFrom(null), "profile");
  assert.equal(accountTabFrom("billing"), "profile");
});
