import type { PreferenceStore } from "./theme.ts";

const STORAGE_KEY = "faultline.issues.autoRefresh";

export const AUTO_REFRESH_INTERVAL_MS = 30_000;

/** On unless the viewer turned it off in this browser. */
export function readAutoRefresh(store: PreferenceStore | null): boolean {
  if (store === null) {
    return true;
  }
  try {
    return store.getItem(STORAGE_KEY) !== "off";
  } catch {
    return true;
  }
}

/** A storage failure only costs the choice its persistence, as for the theme. */
export function writeAutoRefresh(store: PreferenceStore | null, enabled: boolean): void {
  if (store === null) {
    return;
  }
  try {
    store.setItem(STORAGE_KEY, enabled ? "on" : "off");
  } catch {
    // See above.
  }
}
