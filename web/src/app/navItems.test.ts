import assert from "node:assert/strict";
import { test } from "node:test";

import { administrationNavItems, globalNavItems, projectNavItems, projectSettingsNavItems } from "./navItems.ts";

test("everyday navigation is the same for both roles", () => {
  assert.deepEqual(
    globalNavItems().map((item) => item.to),
    ["/issues", "/projects", "/settings/assistants"]
  );
});

// With no grandfathering group, a member reaches nothing until an owner
// builds one for them — so a member must never see a link to the one screen
// that builds them (no link to a screen the server will 403).
test("administration is owner-only", () => {
  assert.deepEqual(administrationNavItems("member"), []);
  assert.deepEqual(
    administrationNavItems("owner").map((item) => item.to),
    ["/settings/users", "/settings/groups", "/settings/data-scrubbing", "/settings/notifications", "/settings/trackers", "/settings/sso"]
  );
});

test("a project offers its issues and one settings entry", () => {
  assert.deepEqual(
    projectNavItems("shop").map((item) => item.to),
    ["/shop/issues", "/shop/settings"]
  );
});

// Inbound filters, notification channels and issue trackers are owner-only on the
// server, listing included: a webhook URL can itself be a credential.
test("the project inbound filters, notifications and issue trackers entries are owner-only and sit before General", () => {
  const memberLinks = projectSettingsNavItems("shop", "member").map((item) => item.to);
  assert.equal(memberLinks.includes("/shop/settings/notifications"), false);
  assert.equal(memberLinks.includes("/shop/settings/inbound-filters"), false);
  assert.equal(memberLinks.includes("/shop/settings/trackers"), false);
  assert.deepEqual(
    projectSettingsNavItems("shop", "owner").slice(-4).map((item) => item.to),
    ["/shop/settings/inbound-filters", "/shop/settings/notifications", "/shop/settings/trackers", "/shop/settings/general"]
  );
});

test("artifacts are discoverable beside artifact tokens for owners and members", () => {
  for (const role of ["owner", "member"] as const) {
    const paths = projectSettingsNavItems("shop", role).map((item) => item.to);
    assert.equal(paths.indexOf("/shop/settings/artifacts"), paths.indexOf("/shop/settings/artifact-tokens") + 1);
  }
});
