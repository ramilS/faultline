import assert from "node:assert/strict";
import { test } from "node:test";

import { ssoProviderEntries, ssoProvidersLabel, ssoStartHref } from "./ssoProvider.ts";

test("ssoProviderEntries lists the reported providers", () => {
  const providers = [
    { slug: "google", name: "Google" },
    { slug: "okta", name: "Okta" }
  ];
  assert.deepEqual(ssoProviderEntries({ enabled: true, provider: "google", providers }), providers);
});

test("ssoProviderEntries falls back to the single provider of an older server", () => {
  assert.deepEqual(ssoProviderEntries({ enabled: true, provider: "zitadel" }), [{ slug: "zitadel", name: "Zitadel" }]);
  assert.deepEqual(ssoProviderEntries({ enabled: true, provider: "corp" }), [{ slug: "corp", name: "SSO" }]);
});

test("ssoProviderEntries offers nothing while SSO is off", () => {
  assert.deepEqual(ssoProviderEntries(undefined), []);
  assert.deepEqual(ssoProviderEntries({ enabled: false, providers: [{ slug: "google", name: "Google" }] }), []);
  assert.deepEqual(ssoProviderEntries({ enabled: true }), []);
});

test("ssoStartHref names the provider and carries next and invite", () => {
  assert.equal(ssoStartHref("okta", {}), "/api/v1/auth/sso/start?provider=okta");
  assert.equal(ssoStartHref("okta", { next: "/issues?q=a&b" }), "/api/v1/auth/sso/start?provider=okta&next=%2Fissues%3Fq%3Da%26b");
  assert.equal(ssoStartHref("okta", { next: null, invite: "t0k" }), "/api/v1/auth/sso/start?provider=okta&invite=t0k");
});

test("ssoProvidersLabel joins provider names", () => {
  const entry = (name: string) => ({ slug: name.toLowerCase(), name });
  assert.equal(ssoProvidersLabel([]), "single sign-on");
  assert.equal(ssoProvidersLabel([entry("Google")]), "Google");
  assert.equal(ssoProvidersLabel([entry("Google"), entry("Okta")]), "Google or Okta");
  assert.equal(ssoProvidersLabel([entry("Google"), entry("Okta"), entry("Zitadel")]), "Google, Okta or Zitadel");
});
