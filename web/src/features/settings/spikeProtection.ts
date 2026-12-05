import type { SpikeProtection, SpikeProtectionInput } from "@/api";

// Mirror the bounds in internal/spike/settings.go.
export const MULTIPLIER_RANGE = { min: 2, max: 1000 } as const;
export const FLOOR_PER_HOUR_RANGE = { min: 1, max: 10_000_000 } as const;

export type SpikeProtectionMode = "default" | "on" | "off";

export interface SpikeProtectionFormValues {
  mode: SpikeProtectionMode;
  multiplier: string;
  floorPerHour: string;
}

export type SpikeProtectionParse =
  { readonly ok: true; readonly input: SpikeProtectionInput } | { readonly ok: false; readonly error: string };

export function spikeProtectionFormValues(protection: SpikeProtection): SpikeProtectionFormValues {
  return {
    mode: protection.enabled === null ? "default" : protection.enabled ? "on" : "off",
    multiplier: protection.multiplier === null ? "" : String(protection.multiplier),
    floorPerHour: protection.floor_per_hour === null ? "" : String(protection.floor_per_hour)
  };
}

interface Range {
  readonly min: number;
  readonly max: number;
}

function parseOptional(raw: string, range: Range): number | null | undefined {
  const trimmed = raw.trim();
  if (trimmed === "") {
    return null;
  }
  const parsed = Number(trimmed);
  if (!/^\d+$/.test(trimmed) || parsed < range.min || parsed > range.max) {
    return undefined;
  }
  return parsed;
}

function rangeText(range: Range): string {
  return `${range.min.toLocaleString("en-US")} and ${range.max.toLocaleString("en-US")}`;
}

export function parseSpikeProtection(values: SpikeProtectionFormValues): SpikeProtectionParse {
  const multiplier = parseOptional(values.multiplier, MULTIPLIER_RANGE);
  if (multiplier === undefined) {
    return {
      ok: false,
      error: `Enter a multiplier between ${rangeText(MULTIPLIER_RANGE)}, or leave it empty for the default.`
    };
  }
  const floor = parseOptional(values.floorPerHour, FLOOR_PER_HOUR_RANGE);
  if (floor === undefined) {
    return {
      ok: false,
      error: `Enter a minimum between ${rangeText(FLOOR_PER_HOUR_RANGE)} events an hour, or leave it empty for the default.`
    };
  }
  const enabled = values.mode === "default" ? null : values.mode === "on";
  return { ok: true, input: { enabled, multiplier, floor_per_hour: floor } };
}

export function eventsPerHour(count: number): string {
  return `${count.toLocaleString("en-US")} ${count === 1 ? "event" : "events"} an hour`;
}

export function describeLimit(protection: SpikeProtection): string {
  const { baseline_per_hour: baseline, effective, limit_per_hour: limit } = protection;
  if (baseline === null) {
    return `${eventsPerHour(limit)}, the minimum: less than a day of history`;
  }
  if (limit === effective.floor_per_hour) {
    return `${eventsPerHour(limit)}, the minimum: ${effective.multiplier} × ${eventsPerHour(baseline)} is below it`;
  }
  return `${eventsPerHour(limit)} (${effective.multiplier} × ${eventsPerHour(baseline)})`;
}
