import assert from "node:assert/strict";
import { test } from "node:test";

import type { ChangedStatus, IssueChange } from "../../api.ts";
import { changeSummary, changeVia } from "./issueChanges.ts";

const base = { id: 1, issue_id: 5, author: null, api_token_id: null, oauth_grant_id: null, created_at: "2026-12-30T10:00:00Z", source: "dashboard" } as const;
const unresolved: ChangedStatus = { status: "unresolved", resolved_in_release: null, ignore_until: null };
const bot = { id: 9, name: "Nightly triage", kind: "agent" } as const;
const ann = { id: 3, name: "Ann", kind: "human" } as const;

function toStatus(after: Partial<ChangedStatus>): IssueChange {
  return { ...base, kind: "status", before: unresolved, after: { ...unresolved, ...after } };
}

const cases: ReadonlyArray<readonly [IssueChange, string]> = [
  [toStatus({ status: "resolved" }), "Unresolved → Resolved"],
  [toStatus({ status: "resolved", resolved_in_release: "0.5.2" }), "Unresolved → Resolved in 0.5.2"],
  [toStatus({ status: "ignored" }), "Unresolved → Ignored"],
  [toStatus({ status: "ignored", ignore_until: { kind: "duration", until: "2026-12-31T10:00:00Z", count: null } }), "Unresolved → Ignored until <2026-12-31T10:00:00Z>"],
  [toStatus({ status: "ignored", ignore_until: { kind: "users", until: null, count: 10 } }), "Unresolved → Ignored until 10 more users"],
  [{ ...base, kind: "title", before: { title: "" }, after: { title: "Checkout" } }, "Title: computed title → “Checkout”"],
  [{ ...base, kind: "assignee", before: { assignee: ann }, after: { assignee: bot } }, "Assignee: Ann → Nightly triage (agent)"],
  [{ ...base, kind: "assignee", before: { assignee: ann }, after: { assignee: null } }, "Assignee: Ann → nobody"],
  [{ ...base, kind: "merge", before: null, after: { merged_issue_id: 7 } }, "Merged issue #7 into this one"]
];

for (const [change, want] of cases) {
  test(`changeSummary: ${want}`, () => {
    assert.equal(changeSummary(change, (iso) => `<${iso}>`), want);
  });
}

test("changeVia names what is not the dashboard", () => {
  assert.equal(changeVia(toStatus({})), null);
  assert.equal(changeVia({ ...toStatus({}), source: "mcp" }), "via MCP");
  assert.equal(changeVia({ ...toStatus({}), source: "telegram" }), "via Telegram");
});
