import assert from "node:assert/strict";
import { test } from "node:test";

import { readLastProject, writeLastProject } from "./lastProject.ts";
import type { PreferenceStore } from "./theme.ts";

test("choosing all projects forgets the last one", () => {
  const values = new Map<string, string>();
  const store: PreferenceStore = {
    getItem: (key) => values.get(key) ?? null,
    setItem: (key, value) => void values.set(key, value)
  };
  writeLastProject(store, "shop");
  assert.equal(readLastProject(store), "shop");
  writeLastProject(store, null);
  assert.equal(readLastProject(store), null);
});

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
