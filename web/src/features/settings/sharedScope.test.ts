import assert from "node:assert/strict";
import { test } from "node:test";

import { describeProjects, servesProject } from "./sharedScope.ts";

test("describeProjects names all projects, the listed ones, or nothing for a project's own", () => {
  assert.equal(describeProjects({ all_projects: true, projects: [] }), "All projects");
  assert.equal(describeProjects({ all_projects: false, projects: ["billing", "shop"] }), "billing, shop");
  assert.equal(describeProjects({ all_projects: false, projects: [] }), null);
});

test("servesProject needs it enabled and the project covered", () => {
  assert.equal(servesProject({ enabled: true, all_projects: true, projects: [] }, "shop"), true);
  assert.equal(servesProject({ enabled: true, all_projects: false, projects: ["shop"] }, "shop"), true);
  assert.equal(servesProject({ enabled: true, all_projects: false, projects: ["billing"] }, "shop"), false);
  assert.equal(servesProject({ enabled: false, all_projects: true, projects: [] }, "shop"), false);
});
