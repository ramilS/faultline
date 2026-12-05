const SSO_PROVIDER_NAMES: Record<string, string> = { google: "Google", zitadel: "Zitadel" };

export function ssoProviderName(provider: string | undefined): string {
  return (provider !== undefined && SSO_PROVIDER_NAMES[provider]) || "SSO";
}
