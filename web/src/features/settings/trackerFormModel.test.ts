import assert from "node:assert/strict";
import { test } from "node:test";

import type { TrackerIntegration, TrackerKind } from "../../api.ts";
import {
  describeDestination,
  formatPreviewBody,
  hasTrackerFormError,
  initialTrackerFormValues,
  toTrackerInput,
  trackerFormErrors,
  withTrackerKind,
  type TrackerFormValues
} from "./trackerFormModel.ts";

const custom: TrackerIntegration = {
  id: 5,
  name: "Board",
  kind: "http",
  target: "https://tracker.example.com/api/issues",
  has_secret: true,
  header_names: ["X-Team"],
  body_template: '{"summary": {{json .Title}}}',
  settings: { method: "PUT", id_pointer: "/data/id", url_pointer: "/data/url", icon: { name: "flag", color: "#7c3aed" } },
  enabled: false,
  all_projects: false,
  projects: ["shop"],
  created_at: "2026-12-01T00:00:00Z"
};
const github: TrackerIntegration = {
  ...custom,
  kind: "github",
  target: "https://api.github.com",
  header_names: [],
  body_template: "",
  settings: { repository: "acme/shop", labels: ["bug", "faultline"] }
};

const FILLED: Record<TrackerKind, Partial<TrackerFormValues>> = {
  linear: { team: " ENG ", labels: "a1b2c3d4-0000-4000-8000-000000000000" },
  github: { repository: " acme/shop ", labels: "bug, faultline, bug" },
  gitlab: { project: "acme/shop" },
  jira: { target: "https://acme.atlassian.net", email: "bot@example.com", project: "SHOP" },
  youtrack: { target: "https://acme.youtrack.cloud", project: "SHOP" },
  http: { target: "https://tracker.example.com/api", iconColor: "#7C3AED" }
};

function filled(kind: TrackerKind, changes: Partial<TrackerFormValues> = {}): TrackerFormValues {
  return { ...withTrackerKind(initialTrackerFormValues(null), kind), name: " Board ", secret: " tok ", ...FILLED[kind], ...changes };
}

const create = (kind: TrackerKind, changes: Partial<TrackerFormValues> = {}) => trackerFormErrors(filled(kind, changes), null, false);

test("each kind sends only its own settings", () => {
  const settings = (kind: TrackerKind) => toTrackerInput(filled(kind), false, false).settings;
  assert.deepEqual(settings("linear"), { team: "ENG", labels: ["a1b2c3d4-0000-4000-8000-000000000000"] });
  assert.deepEqual(settings("github"), { repository: "acme/shop", labels: ["bug", "faultline"] });
  assert.deepEqual(settings("gitlab"), { project: "acme/shop", labels: [] });
  assert.deepEqual(settings("jira"), { email: "bot@example.com", project: "SHOP", issue_type: "Task", labels: [] });
  assert.deepEqual(settings("youtrack"), { project: "SHOP" });
  assert.deepEqual(settings("http"), {
    method: "POST",
    id_pointer: "/id",
    url_pointer: "/url",
    url_template: "",
    icon: { name: "ticket", color: "#7C3AED" }
  });
});

test("a filled form of every kind passes, and headers and a template go only with a custom tracker", () => {
  for (const kind of Object.keys(FILLED) as TrackerKind[]) {
    assert.equal(hasTrackerFormError(create(kind)), false, kind);
    const input = toTrackerInput(filled(kind), false, false);
    assert.equal("headers" in input, kind === "http", kind);
    assert.equal("body_template" in input, kind === "http", kind);
    assert.equal("all_projects" in input, false, kind);
    assert.equal(input.name, "Board");
    assert.equal(input.secret, "tok");
  }
  assert.equal(toTrackerInput(filled("linear", { target: "https://x.example.com" }), false, false).target, "");
});

test("editing an untouched tracker round-trips it and keeps its token and header values", () => {
  assert.deepEqual(toTrackerInput(initialTrackerFormValues(custom), true, true), {
    name: "Board",
    kind: "http",
    target: custom.target,
    enabled: false,
    settings: { ...custom.settings, url_template: "" },
    body_template: custom.body_template,
    headers: [{ name: "X-Team", value: null }],
    all_projects: false,
    projects: ["shop"]
  });
  assert.equal(hasTrackerFormError(trackerFormErrors(initialTrackerFormValues(custom), custom, true)), false);
});

test("removing the saved token sends an empty one", () => {
  assert.equal(toTrackerInput({ ...initialTrackerFormValues(custom), removeSecret: true }, true, true).secret, "");
});

test("a new address needs the token and the header values again", () => {
  const moved = { ...initialTrackerFormValues(custom), target: "https://other.example.com" };
  const errors = trackerFormErrors(moved, custom, true);
  assert.match(errors.secret ?? "", /token again/);
  assert.match(errors.headers ?? "", /X-Team again/);

  const reentered = { ...moved, secret: "new", headers: [{ name: "X-Team", value: "core", stored: true }] };
  assert.equal(hasTrackerFormError(trackerFormErrors(reentered, custom, true)), false);
  assert.equal(trackerFormErrors({ ...moved, removeSecret: true }, custom, true).secret, null);
});

test("a trailing slash or a blank optional URL is not a new address", () => {
  assert.equal(trackerFormErrors({ ...initialTrackerFormValues(custom), target: `${custom.target}/` }, custom, true).secret, null);
  assert.equal(trackerFormErrors({ ...initialTrackerFormValues(github), target: "" }, github, true).secret, null);
});

test("a token is required on create, except for a custom tracker", () => {
  assert.equal(create("linear", { secret: " " }).secret, "Enter the API key.");
  assert.equal(create("http", { secret: "" }).secret, null);
});

test("per-kind fields are checked", () => {
  assert.notEqual(create("linear", { team: "my team" }).team, null);
  assert.notEqual(create("linear", { labels: "bug" }).labels, null);
  assert.notEqual(create("github", { repository: "https://github.com/acme/shop" }).repository, null);
  assert.notEqual(create("gitlab", { project: " " }).project, null);
  assert.notEqual(create("jira", { email: "bot" }).email, null);
  assert.notEqual(create("jira", { project: "SHOP-1" }).project, null);
  assert.notEqual(create("jira", { target: "" }).target, null);
  assert.notEqual(create("jira", { labels: "two words" }).labels, null);
  assert.equal(create("jira", { issueType: "" }).issueType, null);
  assert.equal(create("youtrack", { project: "0-12" }).project, null);
});

test("a custom tracker's answer fields and icon color are checked", () => {
  assert.notEqual(create("http", { idPointer: "data.id" }).pointers, null);
  assert.equal(create("http", { idPointer: "" }).pointers, null);
  assert.equal(create("http", { urlTemplate: "https://tracker.example.com/issue/{{.ID}}" }).urlTemplate, null);
  for (const urlTemplate of ["https://tracker.example.com/issue", "tracker/{{.ID}}", "https://t.example.com/{{.ID}}/{{.ID}}", "https://t.example.com/{{.Key}}"]) {
    assert.notEqual(create("http", { urlTemplate }).urlTemplate, null, urlTemplate);
  }
  assert.notEqual(create("http", { iconColor: "purple" }).iconColor, null);
});

test("switching the kind drops the previous tracker's fields and token but keeps the name and scope", () => {
  const switched = withTrackerKind(filled("jira", { allProjects: false, projects: ["shop"] }), "youtrack");
  assert.deepEqual(
    { name: switched.name, projects: switched.projects, target: switched.target, secret: switched.secret, project: switched.project, email: switched.email },
    { name: " Board ", projects: ["shop"], target: "", secret: "", project: "", email: "" }
  );
});

test("an instance tracker serves all projects or a chosen list", () => {
  assert.notEqual(trackerFormErrors(filled("linear", { allProjects: false }), null, true).projects, null);
  assert.equal(trackerFormErrors(filled("linear", { allProjects: false }), null, false).projects, null);
  assert.deepEqual(toTrackerInput(filled("linear", { allProjects: true, projects: ["shop"] }), false, true).projects, []);
});

test("the list says where tasks go", () => {
  assert.equal(describeDestination({ ...custom, kind: "linear", settings: { team: "ENG" } }), "Team ENG");
  assert.equal(describeDestination(github), "acme/shop at https://api.github.com");
  assert.equal(describeDestination({ ...custom, kind: "jira", target: "https://acme.atlassian.net", settings: { project: "SHOP" } }), "SHOP at https://acme.atlassian.net");
  assert.equal(describeDestination(custom), "PUT https://tracker.example.com/api/issues");
});

test("a JSON preview is indented and any other body is left alone", () => {
  assert.equal(formatPreviewBody('{"a":1}'), '{\n  "a": 1\n}');
  assert.equal(formatPreviewBody("title=x"), "title=x");
});
