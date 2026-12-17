import assert from "node:assert/strict";
import { test } from "node:test";

import { parseCommaList } from "./commaList.ts";

test("a list splits on commas and newlines, trimmed and deduplicated", () => {
  assert.deepEqual(parseCommaList(" production,staging\nproduction ,, \n"), ["production", "staging"]);
  assert.deepEqual(parseCommaList("   "), []);
});
