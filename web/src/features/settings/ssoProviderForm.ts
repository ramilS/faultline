import type { SsoClaimMapping, SsoProvider, SsoProviderInput } from "../../api.ts";

export type SsoPreset = "generic" | "google" | "zitadel";

export interface SsoProviderDraft {
  slug: string;
  name: string;
  issuer: string;
  clientId: string;
  clientSecret: string;
  scopes: string;
  useUserInfo: boolean;
  claims: SsoClaimMapping;
  allowedDomains: string;
  allowedGroups: string;
  linkByEmail: boolean;
}

const NO_CLAIMS: SsoClaimMapping = { email: "", email_verified: "", name: "", domain: "", groups: "" };
const SLUG_PATTERN = /^[a-z0-9][a-z0-9-]{0,31}$/;

export function presetDraft(preset: SsoPreset): SsoProviderDraft {
  const base: SsoProviderDraft = {
    slug: "",
    name: "",
    issuer: "",
    clientId: "",
    clientSecret: "",
    scopes: "",
    useUserInfo: false,
    claims: NO_CLAIMS,
    allowedDomains: "",
    allowedGroups: "",
    linkByEmail: false
  };
  switch (preset) {
    case "google":
      return { ...base, slug: "google", name: "Google", issuer: "https://accounts.google.com", claims: { ...NO_CLAIMS, domain: "hd" } };
    case "zitadel":
      return {
        ...base,
        slug: "zitadel",
        name: "Zitadel",
        scopes: "urn:zitadel:iam:user:resourceowner",
        useUserInfo: true,
        claims: { ...NO_CLAIMS, groups: "urn:zitadel:iam:user:resourceowner:id" }
      };
    case "generic":
      return base;
  }
}

export function draftFromProvider(provider: SsoProvider): SsoProviderDraft {
  return {
    slug: provider.slug,
    name: provider.name,
    issuer: provider.issuer,
    clientId: provider.client_id,
    clientSecret: "",
    scopes: provider.scopes.join(" "),
    useUserInfo: provider.use_userinfo,
    claims: provider.claims,
    allowedDomains: provider.allowed_domains.join(", "),
    allowedGroups: provider.allowed_groups.join(", "),
    linkByEmail: provider.link_by_email
  };
}

function entries(text: string, separator: RegExp): string[] {
  return text
    .split(separator)
    .map((entry) => entry.trim())
    .filter((entry) => entry !== "");
}

export function toSsoProviderInput(draft: SsoProviderDraft): SsoProviderInput {
  return {
    slug: draft.slug.trim(),
    name: draft.name.trim(),
    issuer: draft.issuer.trim(),
    client_id: draft.clientId.trim(),
    client_secret: draft.clientSecret,
    scopes: entries(draft.scopes, /[\s,]+/),
    use_userinfo: draft.useUserInfo,
    claims: {
      email: draft.claims.email.trim(),
      email_verified: draft.claims.email_verified.trim(),
      name: draft.claims.name.trim(),
      domain: draft.claims.domain.trim(),
      groups: draft.claims.groups.trim()
    },
    allowed_domains: entries(draft.allowedDomains, /,/),
    allowed_groups: entries(draft.allowedGroups, /,/),
    link_by_email: draft.linkByEmail
  };
}

/** The first problem the server would also refuse, or null. A blank secret on edit keeps the stored one. */
export function ssoProviderDraftError(draft: SsoProviderDraft, editing: boolean): string | null {
  const input = toSsoProviderInput(draft);
  if (!editing && !SLUG_PATTERN.test(input.slug)) {
    return "Slug must be 1–32 lowercase letters, digits or dashes.";
  }
  if (input.name === "") {
    return "Name is required.";
  }
  if (!editing && !/^https:\/\/|^http:\/\/(localhost|127\.0\.0\.1|\[::1\])(:|\/|$)/.test(input.issuer)) {
    return "Issuer must be an https URL.";
  }
  if (input.client_id === "") {
    return "Client id is required.";
  }
  if (!editing && input.client_secret === "") {
    return "Client secret is required.";
  }
  if (input.allowed_domains.length === 0 && input.allowed_groups.length === 0) {
    return "Allow at least one domain or group, so not everyone the provider knows can sign in.";
  }
  return null;
}
