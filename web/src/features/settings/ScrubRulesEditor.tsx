import { useState } from "react";

import type { ScrubRule } from "@/api";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

import { AddScrubRuleDialog } from "./AddScrubRuleDialog";
import {
  MAX_SCRUB_RULES,
  MAX_SCRUB_RULE_NAME_BYTES,
  MAX_SCRUB_RULE_PATTERN_BYTES,
  MAX_SCRUB_RULE_REPLACEMENT_BYTES
} from "./scrubRules";
import { ScrubPreviewPanel, type RunScrubPreview } from "./ScrubPreviewPanel";

/** What the server puts in place of a match when a rule names nothing: scrub.Filtered. */
const DEFAULT_REPLACEMENT = "[Filtered]";

interface ScrubRulesEditorProps {
  rules: ScrubRule[];
  editable: boolean;
  disabled: boolean;
  onChange: (rules: ScrubRule[]) => void;
  runPreview: RunScrubPreview;
  onAddField?: (name: string) => void;
  hasEvents?: boolean;
}

export function ScrubRulesEditor({ rules, editable, disabled, onChange, runPreview, onAddField, hasEvents }: ScrubRulesEditorProps) {
  const [adding, setAdding] = useState(false);
  const [openRule, setOpenRule] = useState<number | null>(null);
  const locked = !editable || disabled;
  const atLimit = rules.length >= MAX_SCRUB_RULES;

  const update = (index: number, field: "name" | "pattern" | "replacement", value: string) =>
    onChange(rules.map((rule, position) => (position === index ? { ...rule, [field]: value } : rule)));

  return (
    <section className="space-y-4">
      <div className="space-y-1">
        <h3 className="text-sm font-medium">Custom rules</h3>
        <p className="text-muted-foreground text-sm">
          Each rule replaces what its pattern matches in every string of an event, including URLs and breadcrumbs.
          Applies to events received after the change.
        </p>
      </div>

      {rules.length === 0 && (
        <p className="text-muted-foreground rounded-md border border-dashed p-3 text-sm">
          No custom rules. The defaults above still apply.
        </p>
      )}

      {rules.length > 0 && (
        <ul className="divide-border divide-y" aria-label="Custom rules">
          {rules.map((rule, index) => {
            const number = index + 1;
            const isOpen = openRule === index;
            return (
              <li key={index}>
                <fieldset className="space-y-2 py-3">
                  <legend className="sr-only">Rule {number}</legend>
                  <div className="flex flex-wrap items-start justify-between gap-2">
                    <div className="min-w-0 space-y-1 text-sm">
                      <p className="font-medium break-words">{rule.name === "" ? `Rule ${number}` : `${number}. ${rule.name}`}</p>
                      <p className="break-all">
                        <code>{rule.pattern}</code> <span className="text-muted-foreground">becomes</span>{" "}
                        <code>{rule.replacement === "" ? DEFAULT_REPLACEMENT : rule.replacement}</code>
                      </p>
                    </div>
                    {editable && (
                      <div className="flex shrink-0 gap-2">
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          disabled={disabled}
                          aria-expanded={isOpen}
                          aria-label={`${isOpen ? "Close" : "Edit"} rule ${number}`}
                          onClick={() => setOpenRule(isOpen ? null : index)}
                        >
                          {isOpen ? "Close" : "Edit"}
                        </Button>
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          disabled={disabled}
                          aria-label={`Remove rule ${number}`}
                          onClick={() => {
                            setOpenRule(null);
                            onChange(rules.filter((_, position) => position !== index));
                          }}
                        >
                          Remove
                        </Button>
                      </div>
                    )}
                  </div>
                  {isOpen && (
                    <div className="grid gap-2 sm:grid-cols-3">
                      <div className="space-y-1">
                        <Label htmlFor={`rule-${number}-name`}>Rule {number} name</Label>
                        <Input
                          id={`rule-${number}-name`}
                          value={rule.name}
                          maxLength={MAX_SCRUB_RULE_NAME_BYTES}
                          disabled={disabled}
                          onChange={(event) => update(index, "name", event.target.value)}
                        />
                      </div>
                      <div className="space-y-1">
                        <Label htmlFor={`rule-${number}-pattern`}>Rule {number} pattern</Label>
                        <Input
                          id={`rule-${number}-pattern`}
                          className="font-mono"
                          value={rule.pattern}
                          maxLength={MAX_SCRUB_RULE_PATTERN_BYTES}
                          disabled={disabled}
                          onChange={(event) => update(index, "pattern", event.target.value)}
                        />
                      </div>
                      <div className="space-y-1">
                        <Label htmlFor={`rule-${number}-replacement`}>Rule {number} replacement</Label>
                        <Input
                          id={`rule-${number}-replacement`}
                          className="font-mono"
                          value={rule.replacement}
                          maxLength={MAX_SCRUB_RULE_REPLACEMENT_BYTES}
                          disabled={disabled}
                          onChange={(event) => update(index, "replacement", event.target.value)}
                        />
                      </div>
                    </div>
                  )}
                  {rule.description !== undefined && rule.description !== "" && (
                    <p className="text-muted-foreground text-sm">{rule.description}</p>
                  )}
                  {rule.after_built_ins === true && (
                    <p className="text-muted-foreground text-sm">Runs after the built-in scrubbing.</p>
                  )}
                </fieldset>
              </li>
            );
          })}
        </ul>
      )}

      {editable && (
        <div className="space-y-1">
          <Button type="button" variant="outline" disabled={locked || atLimit} onClick={() => setAdding(true)}>
            Add rule
          </Button>
          {atLimit && (
            <p className="text-muted-foreground text-sm">
              The limit of {MAX_SCRUB_RULES} rules is reached. Remove a rule to add another.
            </p>
          )}
        </div>
      )}

      {editable && (
        <>
          <ScrubPreviewPanel rules={rules} runPreview={runPreview} hasEvents={hasEvents} />
          <AddScrubRuleDialog
            open={adding}
            rules={rules}
            runPreview={runPreview}
            onClose={() => setAdding(false)}
            onAddRule={(rule) => onChange([...rules, rule])}
            onAddField={onAddField}
          />
        </>
      )}
    </section>
  );
}
