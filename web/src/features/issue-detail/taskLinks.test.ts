import assert from "node:assert/strict";
import { test } from "node:test";

import { ApiError, type TrackerChoice, type TrackerLink } from "../../api.ts";
import { existingTask, hasRunningCreation, taskFailure, taskHref, taskLabel, trackersWithoutTask, withTask } from "./taskLinks.ts";

const linked: TrackerLink = {
  id: 1,
  integration_id: 7,
  integration_name: "Linear",
  kind: "linear",
  icon: {},
  external_id: "ENG-12",
  external_url: "https://linear.app/acme/issue/ENG-12",
  state: "linked",
  stale: false,
  merged: false,
  created_at: "2026-12-01T00:00:00Z"
};
const linear: TrackerChoice = { id: 7, name: "Linear", kind: "linear", icon: {}, scope: "project" };
const github: TrackerChoice = { id: 8, name: "GitHub", kind: "github", icon: {}, scope: "instance" };

test("a task is named by its id, else by where its URL leads", () => {
  assert.equal(taskLabel(linked), "ENG-12");
  assert.equal(taskLabel({ ...linked, external_id: "", external_url: "https://tracker.example.com/issue/9/?tab=1" }), "tracker.example.com/issue/9");
  assert.equal(taskLabel({ ...linked, external_id: "", external_url: "" }), "Task");
});

test("only an http(s) URL becomes a link", () => {
  assert.equal(taskHref(linked), "https://linear.app/acme/issue/ENG-12");
  assert.equal(taskHref({ ...linked, external_url: "javascript:alert(1)" }), null);
  assert.equal(taskHref({ ...linked, external_url: "" }), null);
});

test("a tracker with a task, even an interrupted one, is not offered again", () => {
  assert.deepEqual(trackersWithoutTask({ links: [linked], integrations: [linear, github] }), [github]);
  assert.deepEqual(trackersWithoutTask({ links: [{ ...linked, state: "pending", stale: true }], integrations: [linear] }), []);
  assert.deepEqual(trackersWithoutTask({ links: [{ ...linked, integration_id: null }], integrations: [linear] }), [linear]);
  assert.deepEqual(trackersWithoutTask({ links: [{ ...linked, merged: true }], integrations: [linear] }), [linear]);
});

test("a creation is running until it is linked or goes stale", () => {
  assert.equal(hasRunningCreation({ links: [{ ...linked, state: "pending" }], integrations: [] }), true);
  assert.equal(hasRunningCreation({ links: [{ ...linked, state: "pending", stale: true }, linked], integrations: [] }), false);
});

test("a task replaces its own earlier state", () => {
  const tasks = { links: [{ ...linked, state: "pending" as const }], integrations: [linear] };
  assert.deepEqual(withTask(tasks, linked), { links: [linked], integrations: [linear] });
});

test("a 409 yields the task it names, and nothing when it names none", () => {
  assert.deepEqual(existingTask(new ApiError(409, "the issue already has this task", null, { error: "…", link: linked })), linked);
  assert.equal(existingTask(new ApiError(409, "the task is still being created; try again in a minute", null, { error: "…" })), null);
  assert.equal(existingTask(new ApiError(500, "boom", null, { link: linked })), null);
});

test("a 502 is the tracker's failure only when it says whether the task may exist", () => {
  assert.deepEqual(taskFailure(new ApiError(502, "http: HTTP 500", null, { error: "http: HTTP 500", reply: "oops", may_exist: true })), {
    message: "http: HTTP 500",
    reply: "oops",
    mayExist: true
  });
  assert.equal(taskFailure(new ApiError(502, "request failed with status 502", null, null)), null);
});
