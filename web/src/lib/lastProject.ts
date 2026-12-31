import type { PreferenceStore } from "./theme.ts";

const STORAGE_KEY = "faultline.lastProject";

export function readLastProject(store: PreferenceStore | null): string | null {
  try {
    return store?.getItem(STORAGE_KEY) ?? null;
  } catch {
    return null;
  }
}

export function writeLastProject(store: PreferenceStore | null, slug: string): void {
  try {
    store?.setItem(STORAGE_KEY, slug);
  } catch {
    return;
  }
}
