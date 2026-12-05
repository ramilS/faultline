import { Plus, Trash2 } from "lucide-react";
import { useCallback, useState, type FormEvent } from "react";
import { Navigate, useParams } from "react-router-dom";

import type { InboundFilterPreset, InboundFilterPresetId, InboundFilters } from "@/api";
import { NotFoundPage } from "@/app/NotFoundPage";
import { api } from "@/apiClient";
import { ErrorState } from "@/components/ErrorState";
import { PageHeader } from "@/components/PageHeader";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { useProjectName } from "@/features/projects/useProjectName";
import {
  RULE_KINDS,
  RULE_MODES,
  dropSummary,
  inboundFiltersInput,
  newRuleDraft,
  ruleDrafts,
  type RuleDraft
} from "@/features/settings/inboundFilterDraft";
import { useAsyncResource } from "@/hooks/useAsyncResource";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";
import { useSaveForm } from "@/hooks/useSaveForm";
import { absoluteTime, compactAge } from "@/lib/time";

export function InboundFiltersPage() {
  const { slug } = useParams<{ slug: string }>();
  return slug === undefined ? <Navigate to="/projects" replace /> : <InboundFiltersScreen slug={slug} />;
}

function InboundFiltersScreen({ slug }: { slug: string }) {
  useDocumentTitle(`Inbound filters · ${useProjectName(slug)}`);
  const { state, reload, replace } = useAsyncResource<InboundFilters>(
    useCallback(() => api.getInboundFilters(slug), [slug])
  );

  if (state.status === "failed" && state.notFound) {
    return <NotFoundPage />;
  }

  return (
    <>
      <PageHeader
        title="Inbound filters"
        description="Drop noise before it is grouped or stored. SDKs still get a success response, and dropped events are only counted."
      />
      <div className="space-y-4 p-4 sm:p-6">
        {state.status === "loading" && <Skeleton className="h-48 w-full" />}
        {state.status === "failed" && <ErrorState message={state.message} onRetry={() => void reload()} />}
        {state.status === "ready" && (
          <InboundFiltersForm slug={slug} initial={state.value} onSaved={replace} />
        )}
      </div>
    </>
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
    <form onSubmit={(event) => void submit(event)} className="max-w-3xl space-y-8">
      <section className="space-y-4">
        <h2 className="text-base font-semibold">Built-in filters</h2>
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
          <h2 className="text-base font-semibold">Custom rules</h2>
          <p className="text-muted-foreground text-sm">
            An event matching any rule is dropped. A glob is exact, or uses <code>*</code> at the start or end:{" "}
            <code>ChunkLoadError*</code>, <code>*ResizeObserver*</code>. A regex is RE2 and matches anywhere; prefix{" "}
            <code>(?i)</code> to ignore case. A message rule also checks every exception value.
          </p>
        </div>
        {rules.length === 0 && <p className="text-muted-foreground text-sm">No custom rules.</p>}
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
      <Button type="submit" disabled={submitting}>
        {submitting ? "Saving…" : "Save"}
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

const selectClassName = "border-input bg-background h-9 rounded-md border px-2 text-sm";

function RuleEditor({ rule, position, onChange, onRemove }: RuleEditorProps) {
  return (
    <li className="space-y-1">
      <div className="flex flex-wrap items-center gap-2">
        <select
          aria-label={`Rule ${position} field`}
          value={rule.kind}
          onChange={(event) => onChange({ kind: event.target.value as RuleDraft["kind"] })}
          className={selectClassName}
        >
          {RULE_KINDS.map((kind) => (
            <option key={kind.value} value={kind.value}>
              {kind.label}
            </option>
          ))}
        </select>
        <select
          aria-label={`Rule ${position} pattern type`}
          value={rule.mode}
          onChange={(event) => onChange({ mode: event.target.value as RuleDraft["mode"] })}
          className={selectClassName}
        >
          {RULE_MODES.map((mode) => (
            <option key={mode.value} value={mode.value}>
              {mode.label}
            </option>
          ))}
        </select>
        <Input
          aria-label={`Rule ${position} pattern`}
          value={rule.pattern}
          maxLength={512}
          onChange={(event) => onChange({ pattern: event.target.value })}
          className="min-w-48 flex-1 font-mono"
        />
        <Button type="button" variant="ghost" size="icon" aria-label={`Remove rule ${position}`} onClick={onRemove}>
          <Trash2 aria-hidden="true" />
        </Button>
      </div>
      {rule.dropped > 0 && <p className="text-muted-foreground text-xs">{dropSummary(rule.dropped)}</p>}
    </li>
  );
}
