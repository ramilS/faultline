import assert from "node:assert/strict";
import { test } from "node:test";

import { toMuteRules } from "./muteRuleModel.ts";

test("toMuteRules trims patterns and drops blank rows", () => {
  assert.deepEqual(
    toMuteRules([
      { field: "title", pattern: "  ^Timeout " },
      { field: "culprit", pattern: "   " },
      { field: "exception_type", pattern: "ChunkLoadError" }
    ]),
    [
      { field: "title", pattern: "^Timeout" },
      { field: "exception_type", pattern: "ChunkLoadError" }
    ]
  );
});
