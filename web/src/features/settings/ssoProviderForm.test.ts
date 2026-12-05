import assert from "node:assert/strict";
import { test } from "node:test";

import type { SsoProvider } from "../../api.ts";
import { draftFromProvider, presetDraft, ssoProviderDraftError, toSsoProviderInput, type SsoProviderDraft } from "./ssoProviderForm.ts";

const complete: SsoProviderDraft = {
  ...presetDraft("generic"),
  slug: "corp",
  name: "Corp",
  issuer: "https://idp.corp.example",
  clientId: "client",
  clientSecret: "secret",
  allowedGroups: "Engineering Team, ops"
};

test("presets prefill what Google and Zitadel need", () => {
  const google = toSsoProviderInput({ ...presetDraft("google"), clientId: "c", clientSecret: "s", allowedDomains: "corp.example" });
  assert.equal(google.issuer, "https://accounts.google.com");
  assert.equal(google.claims.domain, "hd");
  const zitadel = toSsoProviderInput(presetDraft("zitadel"));
  assert.deepEqual(zitadel.scopes, ["urn:zitadel:iam:user:resourceowner"]);
  assert.equal(zitadel.use_userinfo, true);
  assert.equal(zitadel.claims.groups, "urn:zitadel:iam:user:resourceowner:id");
});

test("toSsoProviderInput splits scopes on spaces and allowlists on commas only", () => {
  const input = toSsoProviderInput({ ...complete, scopes: " groups, offline_access  email ", allowedDomains: " Corp.example ,," });
  assert.deepEqual(input.scopes, ["groups", "offline_access", "email"]);
  assert.deepEqual(input.allowed_groups, ["Engineering Team", "ops"]);
  assert.deepEqual(input.allowed_domains, ["Corp.example"]);
});

test("draftFromProvider leaves the secret blank so saving keeps it", () => {
  const provider: SsoProvider = {
    slug: "corp",
    name: "Corp",
    issuer: "https://idp.corp.example",
    client_id: "client",
    client_secret_set: true,
    scopes: ["groups"],
    use_userinfo: false,
    claims: { email: "", email_verified: "", name: "", domain: "", groups: "roles" },
    allowed_domains: [],
    allowed_groups: ["eng", "ops"],
    link_by_email: true,
    source: "api",
    created_at: null,
    updated_at: null
  };
  const draft = draftFromProvider(provider);
  assert.equal(draft.clientSecret, "");
  assert.equal(draft.allowedGroups, "eng, ops");
  assert.equal(ssoProviderDraftError(draft, true), null);
  assert.equal(toSsoProviderInput(draft).client_secret, "");
});

test("ssoProviderDraftError names the first problem", () => {
  const cases: [Partial<SsoProviderDraft>, boolean, string | null][] = [
    [{}, false, null],
    [{ slug: "Corp" }, false, "Slug must be 1–32 lowercase letters, digits or dashes."],
    [{ slug: "Corp" }, true, null],
    [{ name: " " }, false, "Name is required."],
    [{ issuer: "http://idp.corp.example" }, false, "Issuer must be an https URL."],
    [{ issuer: "http://localhost:8081/realms/x" }, false, null],
    [{ clientId: "" }, false, "Client id is required."],
    [{ clientSecret: "" }, false, "Client secret is required."],
    [{ clientSecret: "" }, true, null],
    [{ allowedGroups: " , " }, false, "Allow at least one domain or group, so not everyone the provider knows can sign in."]
  ];
  for (const [change, editing, want] of cases) {
    assert.equal(ssoProviderDraftError({ ...complete, ...change }, editing), want, JSON.stringify(change));
  }
});
