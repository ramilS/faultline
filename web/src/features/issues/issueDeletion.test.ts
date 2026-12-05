import { test } from "node:test";
import assert from "node:assert/strict";

import type { DeletedMatchingIssues } from "../../api.ts";
import { deleteIssueSelection, deletionConfirmation } from "./issueDeletion.ts";

function unexpected(): never {
  throw new Error("unexpected call");
}

test("a selection over the per-call cap is deleted in batches of 100 ids", async () => {
  const batches: number[][] = [];
  const ids = Array.from({ length: 205 }, (_, index) => index + 1);

  const deleted = await deleteIssueSelection(
    {
      deleteIssues: async (batch) => {
        batches.push([...batch]);
        return batch.length;
      },
      deleteMatchingIssues: unexpected
    },
    { kind: "selected", ids }
  );

  assert.deepEqual(batches.map((batch) => batch.length), [100, 100, 5]);
  assert.deepEqual(batches.flat(), ids);
  assert.equal(deleted, 205);
});

test("a filter deletion repeats until the server reports nothing more", async () => {
  const answers: DeletedMatchingIssues[] = [
    { deleted: 1000, has_more: true },
    { deleted: 1000, has_more: true },
    { deleted: 3, has_more: false }
  ];
  let calls = 0;

  const deleted = await deleteIssueSelection(
    { deleteIssues: unexpected, deleteMatchingIssues: async () => answers[calls++] },
    { kind: "matching", slug: "web", filters: { statuses: ["unresolved"] } }
  );

  assert.equal(calls, 3);
  assert.equal(deleted, 2003);
});

test("a filter deletion stops when a call deletes nothing even if more was reported", async () => {
  let calls = 0;

  const deleted = await deleteIssueSelection(
    {
      deleteIssues: unexpected,
      deleteMatchingIssues: async () => {
        calls++;
        return { deleted: 0, has_more: true };
      }
    },
    { kind: "matching", slug: "web", filters: {} }
  );

  assert.equal(calls, 1);
  assert.equal(deleted, 0);
});

test("the confirmation names what goes and that it cannot come back", () => {
  assert.match(deletionConfirmation({ kind: "selected", ids: [1] }), /permanently deletes the issue and all of its events/);
  assert.match(deletionConfirmation({ kind: "selected", ids: [1, 2] }), /permanently deletes the 2 selected issues and all of their events/);
  assert.match(deletionConfirmation({ kind: "matching", slug: "web", filters: {} }), /every issue in this project that matches the current filters/);
});
