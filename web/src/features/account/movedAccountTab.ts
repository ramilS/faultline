const ACCOUNT = "/settings/account";
const ASSISTANTS = "/settings/assistants";

const MOVED_TABS = new Map([
  ["profile", ACCOUNT],
  ["security", `${ACCOUNT}#sign-in`],
  ["sessions", `${ACCOUNT}#sessions`],
  ["notifications", `${ACCOUNT}#telegram`],
  ["ai", ASSISTANTS],
  ["api", ASSISTANTS]
]);

/** Where an old `?tab=` link leads now, or null when the address names no old tab. */
export function movedAccountTab(tab: string | null): string | null {
  return tab === null ? null : (MOVED_TABS.get(tab) ?? null);
}
