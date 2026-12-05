import type { NotificationMuteField, NotificationMuteRule } from "../../api.ts";

export const MUTE_FIELDS: Record<NotificationMuteField, string> = {
  title: "Title",
  culprit: "Culprit",
  exception_type: "Exception type"
};

export const MUTE_FIELD_ORDER = Object.keys(MUTE_FIELDS) as NotificationMuteField[];

export const MAX_MUTE_RULES = 20;

export const NEW_MUTE_RULE: NotificationMuteRule = { field: "title", pattern: "" };

/** Trims the patterns and drops rows left blank; the server checks the regular expressions. */
export function toMuteRules(rows: readonly NotificationMuteRule[]): NotificationMuteRule[] {
  return rows.map((row) => ({ field: row.field, pattern: row.pattern.trim() })).filter((row) => row.pattern !== "");
}
