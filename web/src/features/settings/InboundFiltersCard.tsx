import { Plus } from "lucide-react";
import { useState, type FormEvent } from "react";

import type { InboundFilterPreset, InboundFilterPresetId, InboundFilters } from "@/api";
import { api } from "@/apiClient";
import { ErrorState } from "@/components/ErrorState";
import { SettingsCard } from "@/components/SettingsCard";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import {
  RULE_KINDS,
  RULE_MODES,
  dropSummary,
  inboundFiltersInput,
  newRuleDraft,
  ruleDrafts,
  type RuleDraft
} from "@/features/settings/inboundFilterDraft";
import type { AsyncResource } from "@/hooks/useAsyncResource";
import { useSaveForm } from "@/hooks/useSaveForm";
import { absoluteTime, compactAge } from "@/lib/time";

interface InboundFiltersCardProps {
  slug: string;
  filters: AsyncResource<InboundFilters>;
}

export function InboundFiltersCard({ slug, filters: { state, reload, replace } }: InboundFiltersCardProps) {
  return (
    <SettingsCard
      id="inbound-filters"
      title="Inbound filters"
      description="Drop noise before it is grouped. SDKs still get a success response, and dropped events are only counted."
    >
      {state.status === "loading" && <Skeleton className="h-48 w-full" />}
      {state.status === "failed" && <ErrorState message={state.message} onRetry={() => void reload()} />}
      {state.status === "ready" && <InboundFiltersForm slug={slug} initial={state.value} onSaved={replace} />}
    </SettingsCard>
  );
}

interface InboundFiltersFormProps {
  slug: string;
  initial: InboundFilters;
  onSaved: (saved: InboundFilters) => void;
}

function InboundFiltersForm({ slug, initial, onSaved }: InboundFiltersFormProps) {
  const [presets, setPresets] = useState<InboundFilterPresetId[]>(
    initial.presets.filter((preset) => preset.enabled).map((preset) => preset.id)
  );
  const [rules, setRules] = useState<RuleDraft[]>(() => ruleDrafts(initial.rules));
  const { submitting, error, saved, setError, touch, submit: save } = useSaveForm();

  const togglePreset = (id: InboundFilterPresetId, enabled: boolean) => {
    setPresets((current) => (enabled ? [...current, id] : current.filter((value) => value !== id)));
    touch();
  };

  const updateRule = (key: string, change: Partial<RuleDraft>) => {
    setRules((current) => current.map((rule) => (rule.key === key ? { ...rule, ...change } : rule)));
    touch();
  };

  const removeRule = (key: string) => {
    setRules((current) => current.filter((rule) => rule.key !== key));
    touch();
  };

  const addRule = () => {
    setRules((current) => [...current, newRuleDraft()]);
    touch();
  };

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const input = inboundFiltersInput(presets, rules);
    if (typeof input === "string") {
      setError(input);
      return;
    }
    await save(async () => {
      const stored = await api.updateInboundFilters(slug, input);
      setRules(ruleDrafts(stored.rules));
      onSaved(stored);
    });
  };

  return (
    <form onSubmit={(event) => void submit(event)} className="space-y-6">
      <section className="space-y-4">
        <h3 className="text-sm font-medium">Built-in filters</h3>
        {initial.presets.map((preset) => (
          <PresetToggle
            key={preset.id}
            preset={preset}
            checked={presets.includes(preset.id)}
            onChange={(enabled) => togglePreset(preset.id, enabled)}
          />
        ))}
      </section>

      <section className="space-y-4">
        <div className="space-y-1">
          <h3 className="text-sm font-medium">Custom rules</h3>
          <p className="text-muted-foreground text-sm">
            An event matching any rule is dropped. A glob is exact, or uses <code>*</code> at the start or end:{" "}
            <code>ChunkLoadError*</code>, <code>*ResizeObserver*</code>. A regex is RE2 and matches anywhere; prefix{" "}
            <code>(?i)</code> to ignore case. A message rule also checks every exception value.
          </p>
        </div>
        <ol className="space-y-3">
          {rules.map((rule, index) => (
            <RuleEditor
              key={rule.key}
              rule={rule}
              position={index + 1}
              onChange={(change) => updateRule(rule.key, change)}
              onRemove={() => removeRule(rule.key)}
            />
          ))}
        </ol>
        <Button type="button" variant="outline" size="sm" onClick={addRule}>
          <Plus aria-hidden="true" />
          Add rule
        </Button>
      </section>

      <p className="text-muted-foreground text-sm">
        Changes apply to events received within about 30 seconds of saving. Counts are updated every few seconds;
        removing a rule clears its count.
      </p>
      {error !== null && (
        <p role="alert" className="text-destructive text-sm">
          {error}
        </p>
      )}
      {saved && (
        <p role="status" className="text-sm">
          Saved.
        </p>
      )}
      <Button type="submit" variant="outline" disabled={submitting}>
        {submitting ? "Saving…" : "Save filters"}
      </Button>
    </form>
  );
}

interface PresetToggleProps {
  preset: InboundFilterPreset;
  checked: boolean;
  onChange: (enabled: boolean) => void;
}

function PresetToggle({ preset, checked, onChange }: PresetToggleProps) {
  const id = `inbound-preset-${preset.id}`;
  return (
    <div className="flex items-start gap-3">
      <Checkbox id={id} checked={checked} onCheckedChange={(value) => onChange(value === true)} />
      <div className="space-y-1">
        <Label htmlFor={id}>{preset.name}</Label>
        <p className="text-muted-foreground text-sm">{preset.description}</p>
        {preset.dropped > 0 && (
          <p className="text-muted-foreground text-xs">
            {dropSummary(preset.dropped)}
            {preset.last_dropped_at !== null && (
              <>
                {", last "}
                <time dateTime={preset.last_dropped_at} title={absoluteTime(preset.last_dropped_at)}>
                  {compactAge(preset.last_dropped_at)} ago
                </time>
              </>
            )}
          </p>
        )}
      </div>
    </div>
  );
}

interface RuleEditorProps {
  rule: RuleDraft;
  position: number;
  onChange: (change: Partial<RuleDraft>) => void;
  onRemove: () => void;
}

function labelOf<T extends string>(options: ReadonlyArray<{ value: T; label: string }>, value: T): string {
  return options.find((option) => option.value === value)?.label ?? value;
}

function RuleEditor({ rule, position, onChange, onRemove }: RuleEditorProps) {
  const [open, setOpen] = useState(rule.pattern === "");

  return (
    <li className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="min-w-0 text-sm break-all">
          {position}. {labelOf(RULE_KINDS, rule.kind)}, {labelOf(RULE_MODES, rule.mode).toLowerCase()}: <code>{rule.pattern}</code>
        </p>
        <div className="flex shrink-0 gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            aria-expanded={open}
            aria-label={`${open ? "Close" : "Edit"} rule ${position}`}
            onClick={() => setOpen(!open)}
          >
            {open ? "Close" : "Edit"}
          </Button>
          <Button type="button" variant="outline" size="sm" aria-label={`Remove rule ${position}`} onClick={onRemove}>
            Remove
          </Button>
        </div>
      </div>
      {open && (
        <div className="flex flex-wrap items-center gap-2">
          <Select value={rule.kind} onValueChange={(value) => onChange({ kind: value as RuleDraft["kind"] })}>
            <SelectTrigger aria-label={`Rule ${position} field`}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {RULE_KINDS.map((option) => (
                <SelectItem key={option.value} value={option.value}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Select value={rule.mode} onValueChange={(value) => onChange({ mode: value as RuleDraft["mode"] })}>
            <SelectTrigger aria-label={`Rule ${position} pattern type`}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {RULE_MODES.map((option) => (
                <SelectItem key={option.value} value={option.value}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Input
            aria-label={`Rule ${position} pattern`}
            value={rule.pattern}
            maxLength={512}
            onChange={(event) => onChange({ pattern: event.target.value })}
            className="min-w-48 flex-1 font-mono"
          />
        </div>
      )}
      {rule.dropped > 0 && <p className="text-muted-foreground text-xs">{dropSummary(rule.dropped)}</p>}
    </li>
  );
}
