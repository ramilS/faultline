import type {
  InboundFilterKind,
  InboundFilterMode,
  InboundFilterRule,
  InboundFilterRuleInput,
  InboundFiltersInput,
  InboundFilterPresetId
} from "@/api";

export const RULE_KINDS: readonly { value: InboundFilterKind; label: string }[] = [
  { value: "error_type", label: "Exception type" },
  { value: "message", label: "Message" },
  { value: "release", label: "Release" },
  { value: "user_agent", label: "User agent" },
  { value: "environment", label: "Environment" }
];

export const RULE_MODES: readonly { value: InboundFilterMode; label: string }[] = [
  { value: "glob", label: "Glob" },
  { value: "regex", label: "Regex" }
];

export interface RuleDraft extends InboundFilterRuleInput {
  key: string;
  dropped: number;
}

let nextDraftKey = 0;

export function newRuleDraft(): RuleDraft {
  nextDraftKey += 1;
  return { key: `new-${nextDraftKey}`, kind: "message", mode: "glob", pattern: "", dropped: 0 };
}

export function ruleDrafts(rules: readonly InboundFilterRule[]): RuleDraft[] {
  return rules.map((rule) => ({
    key: rule.id,
    id: rule.id,
    kind: rule.kind,
    mode: rule.mode,
    pattern: rule.pattern,
    dropped: rule.dropped
  }));
}

export function inboundFiltersInput(
  presets: readonly InboundFilterPresetId[],
  rules: readonly RuleDraft[]
): InboundFiltersInput | string {
  const blank = rules.findIndex((rule) => rule.pattern.trim() === "");
  if (blank !== -1) {
    return `Rule ${blank + 1}: enter a pattern.`;
  }
  return {
    presets: [...presets],
    rules: rules.map(({ id, kind, mode, pattern }) => (id === undefined ? { kind, mode, pattern } : { id, kind, mode, pattern }))
  };
}

export function dropSummary(dropped: number): string {
  return dropped === 1 ? "1 event dropped" : `${dropped.toLocaleString("en-US")} events dropped`;
}
