// Mirrors MaxEventRateLimitPerMinute in internal/project/event_rate_limit.go.
export const MAX_PROJECT_EVENTS_PER_MINUTE = 1_000_000;

export type ProjectRateLimitResult =
  | { readonly ok: true; readonly value: number | null }
  | { readonly ok: false; readonly error: string };

/** An empty field removes the project-wide limit. */
export function parseProjectRateLimit(raw: string): ProjectRateLimitResult {
  const trimmed = raw.trim();
  if (trimmed === "") {
    return { ok: true, value: null };
  }
  const parsed = Number(trimmed);
  if (!/^\d+$/.test(trimmed) || parsed < 1 || parsed > MAX_PROJECT_EVENTS_PER_MINUTE) {
    return {
      ok: false,
      error: `Enter a whole number between 1 and ${MAX_PROJECT_EVENTS_PER_MINUTE.toLocaleString("en-US")}, or leave it empty for no limit.`
    };
  }
  return { ok: true, value: parsed };
}
