import assert from "node:assert/strict";
import { test } from "node:test";

import { feedbackAuthor, feedbackCountLabel } from "./userFeedback.ts";

test("feedbackAuthor names whatever the user gave", () => {
  const cases: Array<[string | null, string | null, string]> = [
    ["Jane Doe", "jane@example.com", "Jane Doe <jane@example.com>"],
    ["Jane Doe", null, "Jane Doe"],
    [null, "jane@example.com", "jane@example.com"],
    [null, null, "Anonymous"]
  ];
  for (const [name, email, want] of cases) {
    assert.equal(feedbackAuthor({ name, contact_email: email }), want);
  }
});

test("feedbackCountLabel says when the list is cut", () => {
  assert.equal(feedbackCountLabel(1, 1), "1 submission");
  assert.equal(feedbackCountLabel(3, 3), "3 submissions");
  assert.equal(feedbackCountLabel(120, 50), "120 submissions, newest 50 shown");
});
