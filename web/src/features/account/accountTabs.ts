const ACCOUNT_TABS = ["profile", "security", "notifications", "ai"] as const;
export type AccountTab = (typeof ACCOUNT_TABS)[number];

const LEGACY_TABS: Readonly<Record<string, AccountTab>> = { sessions: "security", api: "ai" };

export function accountTabFrom(value: string | null): AccountTab {
  if (value === null) {
    return "profile";
  }
  const tab = ACCOUNT_TABS.find((candidate) => candidate === value);
  return tab ?? LEGACY_TABS[value] ?? "profile";
}
