import assert from "node:assert/strict";
import { test } from "node:test";

import { isHexColor } from "./trackerIcons.ts";

test("only #rrggbb is a color", () => {
  assert.equal(isHexColor("#7c3aed"), true);
  assert.equal(isHexColor("#7C3AED"), true);
  for (const color of ["", "#fff", "red", "#7c3aed; background: url(https://x)", "#7c3aed\n"]) {
    assert.equal(isHexColor(color), false, color);
  }
});
