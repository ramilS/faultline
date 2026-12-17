import assert from "node:assert/strict";
import { test } from "node:test";

import { contextIcon } from "./contextIcon.ts";
import type { EventContext } from "./payloadReaders.ts";

function context(name: string, ...labels: string[]): EventContext {
  return { name, fields: labels.map((label) => ({ label, value: "x" })) };
}

test("a context is identified by its name field", () => {
  assert.deepEqual(contextIcon(context("OS", "version", "name")), { category: "os", fieldLabel: "name" });
  assert.deepEqual(contextIcon(context("runtime", "name")), { category: "runtime", fieldLabel: "name" });
});

test("a device is identified by its manufacturer, then by its model", () => {
  assert.deepEqual(contextIcon(context("device", "family", "model", "manufacturer")), {
    category: "device",
    fieldLabel: "manufacturer"
  });
  assert.deepEqual(contextIcon(context("device", "family", "model")), { category: "device", fieldLabel: "model" });
});

test("other contexts and contexts without an identifying field get no icon", () => {
  assert.equal(contextIcon(context("app", "name")), null);
  assert.equal(contextIcon(context("constructor", "name")), null);
  assert.equal(contextIcon(context("os", "version")), null);
});
