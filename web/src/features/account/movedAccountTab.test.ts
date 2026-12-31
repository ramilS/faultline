import assert from "node:assert/strict";
import { test } from "node:test";

import { movedAccountTab } from "./movedAccountTab.ts";

test("leads every old tab to its section", () => {
  assert.equal(movedAccountTab("security"), "/settings/account#sign-in");
  assert.equal(movedAccountTab("sessions"), "/settings/account#sessions");
  assert.equal(movedAccountTab("notifications"), "/settings/account#telegram");
  assert.equal(movedAccountTab("ai"), "/settings/assistants");
  assert.equal(movedAccountTab("api"), "/settings/assistants");
});

test("leaves other addresses alone", () => {
  assert.equal(movedAccountTab(null), null);
  assert.equal(movedAccountTab("billing"), null);
});
