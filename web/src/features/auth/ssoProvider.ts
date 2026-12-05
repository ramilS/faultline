import type { AuthProviders, SsoProviderEntry } from "../../api.ts";

const PRESET_NAMES: Record<string, string> = { google: "Google", zitadel: "Zitadel" };

/** The providers to offer, also from a server that reports only `provider`. */
export function ssoProviderEntries(sso: AuthProviders["sso"] | undefined): SsoProviderEntry[] {
  if (sso?.enabled !== true) {
    return [];
  }
  if (sso.providers !== undefined && sso.providers.length > 0) {
    return sso.providers;
  }
  if (sso.provider === undefined) {
    return [];
  }
  return [{ slug: sso.provider, name: PRESET_NAMES[sso.provider] ?? "SSO" }];
}

export function ssoStartHref(slug: string, options: { next?: string | null; invite?: string }): string {
  const query = new URLSearchParams({ provider: slug });
  if (options.next !== undefined && options.next !== null) {
    query.set("next", options.next);
  }
  if (options.invite !== undefined) {
    query.set("invite", options.invite);
  }
  return `/api/v1/auth/sso/start?${query.toString()}`;
}

/** "Google", "Google or Okta", "Google, Okta or Zitadel". */
export function ssoProvidersLabel(entries: readonly SsoProviderEntry[]): string {
  const names = entries.map((entry) => entry.name);
  if (names.length === 0) {
    return "single sign-on";
  }
  if (names.length === 1) {
    return names[0];
  }
  return `${names.slice(0, -1).join(", ")} or ${names[names.length - 1]}`;
}
