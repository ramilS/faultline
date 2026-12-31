const ACCOUNT_TABS = ["profile", "security", "notifications"] as const;
export type AccountTab = (typeof ACCOUNT_TABS)[number];

const LEGACY_TABS: Readonly<Record<string, AccountTab>> = { sessions: "security" };

const ASSISTANTS_TABS: readonly (string | null)[] = ["ai", "api"];

export function movedToAssistants(value: string | null): boolean {
  return ASSISTANTS_TABS.includes(value);
}

export function accountTabFrom(value: string | null): AccountTab {
  if (value === null) {
    return "profile";
  }
  const tab = ACCOUNT_TABS.find((candidate) => candidate === value);
  return tab ?? LEGACY_TABS[value] ?? "profile";
}
