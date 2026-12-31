import assert from "node:assert/strict";
import { test } from "node:test";

import { readLastProject, writeLastProject } from "./lastProject.ts";
import type { PreferenceStore } from "./theme.ts";

test("a browser that refuses storage has no last project", () => {
  const throwing: PreferenceStore = {
    getItem: () => {
      throw new Error("denied");
    },
    setItem: () => {
      throw new Error("denied");
    }
  };
  assert.equal(readLastProject(null), null);
  assert.equal(readLastProject(throwing), null);
  assert.doesNotThrow(() => writeLastProject(throwing, "shop"));
});
