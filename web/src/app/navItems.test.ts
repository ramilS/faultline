import assert from "node:assert/strict";
import { test } from "node:test";

import {
  administrationNavGroups,
  administrationNavItems,
  globalNavItems,
  projectSettingsNavGroups,
  scopeNavItems,
  settingsAreaAt
} from "./navItems.ts";

test("everyday navigation is the same for both roles", () => {
  assert.deepEqual(
    globalNavItems().map((item) => item.to),
    ["/projects", "/settings/assistants"]
  );
});

// With no grandfathering group, a member reaches nothing until an owner
// builds one for them — so a member must never see a link to the one screen
// that builds them (no link to a screen the server will 403).
test("administration is owner-only", () => {
  assert.deepEqual(administrationNavGroups("member"), []);
  assert.deepEqual(administrationNavItems("member"), []);
  assert.deepEqual(
    administrationNavItems("owner").map((item) => item.to),
    ["/settings/users"]
  );
  assert.deepEqual(
    administrationNavGroups("owner").map((group) => [group.label, group.items.map((item) => item.to)]),
    [
      ["Access", ["/settings/users", "/settings/groups", "/settings/sso"]],
      ["For all projects", ["/settings/data-scrubbing", "/settings/notifications", "/settings/trackers"]]
    ]
  );
});

test("issues follow the chosen project, and only a project has settings", () => {
  assert.deepEqual(
    scopeNavItems("shop").map((item) => item.to),
    ["/shop/issues", "/shop/settings"]
  );
  assert.deepEqual(
    scopeNavItems(null).map((item) => item.to),
    ["/issues"]
  );
});

const areaCases: ReadonlyArray<[string, string | null, "owner" | "member", string | null]> = [
  ["/shop/settings/keys", "shop", "member", "project"],
  ["/shop/issues", "shop", "owner", null],
  ["/settings/trackers", "shop", "owner", "administration"],
  ["/settings/users", null, "member", null],
  ["/settings/account", "shop", "owner", null],
  ["/settings/assistants", "shop", "owner", null]
];

for (const [pathname, scope, role, expected] of areaCases) {
  test(`${pathname} for a ${role} opens ${expected ?? "no"} settings navigation`, () => {
    assert.equal(settingsAreaAt(pathname, scope, role)?.kind ?? null, expected);
  });
}

const settingsPaths = (role: "owner" | "member") =>
  projectSettingsNavGroups("shop", role).map((group) => [group.label, group.items.map((item) => item.to)]);

const EVERYONES_GROUPS = [
  [null, ["/shop/settings/general"]],
  ["Setup", ["/shop/settings/keys", "/shop/settings/debug-files"]],
  ["Event processing", ["/shop/settings/filters", "/shop/settings/grouping", "/shop/settings/data-scrubbing"]]
];

// Notification channels and issue trackers are owner-only on the server, listing
// included: a webhook URL can itself be a credential.
test("a member's project settings have no integrations group", () => {
  assert.deepEqual(settingsPaths("member"), EVERYONES_GROUPS);
  assert.deepEqual(settingsPaths("owner"), [
    ...EVERYONES_GROUPS,
    ["Integrations", ["/shop/settings/notifications", "/shop/settings/trackers"]]
  ]);
});
