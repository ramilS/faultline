import assert from "node:assert/strict";
import { test } from "node:test";

import { MAX_PROJECT_EVENTS_PER_MINUTE, parseProjectRateLimit } from "./projectRateLimit.ts";

test("an empty field removes the limit", () => {
  assert.deepEqual(parseProjectRateLimit("  "), { ok: true, value: null });
});

test("accepts whole numbers up to the server's bound", () => {
  assert.deepEqual(parseProjectRateLimit(" 600 "), { ok: true, value: 600 });
  assert.deepEqual(parseProjectRateLimit(String(MAX_PROJECT_EVENTS_PER_MINUTE)), { ok: true, value: MAX_PROJECT_EVENTS_PER_MINUTE });
});

test("refuses what the server would refuse", () => {
  for (const raw of ["0", "-5", "1.5", "ten", String(MAX_PROJECT_EVENTS_PER_MINUTE + 1)]) {
    assert.equal(parseProjectRateLimit(raw).ok, false, raw);
  }
});
