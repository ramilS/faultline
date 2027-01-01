import type { PreferenceStore } from "./theme.ts";

const STORAGE_KEY = "polundra.lastProject";
const ALL_PROJECTS = "";

export function readLastProject(store: PreferenceStore | null): string | null {
  try {
    const stored = store?.getItem(STORAGE_KEY) ?? ALL_PROJECTS;
    return stored === ALL_PROJECTS ? null : stored;
  } catch {
    return null;
  }
}

export function writeLastProject(store: PreferenceStore | null, slug: string | null): void {
  try {
    store?.setItem(STORAGE_KEY, slug ?? ALL_PROJECTS);
  } catch {
    return;
  }
}
