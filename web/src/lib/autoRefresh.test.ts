import assert from "node:assert/strict";
import { test } from "node:test";

import { readAutoRefresh, writeAutoRefresh } from "./autoRefresh.ts";
import type { PreferenceStore } from "./theme.ts";

function memoryStore(): PreferenceStore & { values: Map<string, string> } {
  const values = new Map<string, string>();
  return { values, getItem: (key) => values.get(key) ?? null, setItem: (key, value) => void values.set(key, value) };
}

test("auto-refresh is on until turned off, and the choice is remembered", () => {
  const store = memoryStore();
  assert.equal(readAutoRefresh(store), true);

  writeAutoRefresh(store, false);
  assert.equal(readAutoRefresh(store), false);

  writeAutoRefresh(store, true);
  assert.equal(readAutoRefresh(store), true);
});

test("auto-refresh stays on when storage is unavailable or throws", () => {
  const throwing: PreferenceStore = {
    getItem: () => {
      throw new Error("denied");
    },
    setItem: () => {
      throw new Error("denied");
    }
  };
  assert.equal(readAutoRefresh(null), true);
  assert.equal(readAutoRefresh(throwing), true);
  assert.doesNotThrow(() => writeAutoRefresh(throwing, false));
});
