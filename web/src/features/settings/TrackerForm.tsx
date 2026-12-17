import { useState, type FormEvent } from "react";

import type { TrackerIntegration, TrackerKind } from "@/api";
import { api } from "@/apiClient";
import { TrackerIcon } from "@/components/TrackerIcon";
import { Button } from "@/components/ui/button";
import { DialogFooter } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { messageFor } from "@/errors";
import { CheckboxField } from "@/features/settings/CheckboxField";
import { CustomTrackerFields } from "@/features/settings/CustomTrackerFields";
import { describedBy, Field } from "@/features/settings/Field";
import { ProjectScopeField } from "@/features/settings/ProjectScopeField";
import {
  hasTrackerFormError,
  initialTrackerFormValues,
  NO_TRACKER_FORM_ERRORS,
  toTrackerInput,
  trackerFormErrors,
  withTrackerKind,
  type TrackerFormValues
} from "@/features/settings/trackerFormModel";
import { TRACKER_KIND_ORDER, TRACKER_KINDS } from "@/features/settings/trackerKinds";

interface TrackerFormProps {
  slug: string | null;
  integration: TrackerIntegration | null;
  onSaved: () => Promise<void>;
  onCancel: () => void;
}

export function TrackerForm({ slug, integration, onSaved, onCancel }: TrackerFormProps) {
  const isEditing = integration !== null;
  const instance = slug === null;
  const [values, setValues] = useState<TrackerFormValues>(() => initialTrackerFormValues(integration));
  const [errors, setErrors] = useState(NO_TRACKER_FORM_ERRORS);
  const [submitError, setSubmitError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const replace = (next: TrackerFormValues) => {
    setValues(next);
    setErrors(NO_TRACKER_FORM_ERRORS);
    setSubmitError(null);
  };
  const update = (changes: Partial<TrackerFormValues>) => replace({ ...values, ...changes });

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const found = trackerFormErrors(values, integration, instance);
    if (hasTrackerFormError(found)) {
      setErrors(found);
      return;
    }
    const input = toTrackerInput(values, isEditing, instance);
    setSubmitting(true);
    setSubmitError(null);
    try {
      if (integration === null) {
        await api.createTrackerIntegration(slug, input);
      } else {
        await api.updateTrackerIntegration(slug, integration.id, input);
      }
      await onSaved();
    } catch (caught) {
      setSubmitError(messageFor(caught));
    } finally {
      setSubmitting(false);
    }
  };

  const spec = TRACKER_KINDS[values.kind];
  const hasStoredSecret = integration?.has_secret === true;

  return (
    <form onSubmit={submit} noValidate className="flex min-h-0 flex-col">
      <div className="-mx-6 min-h-0 space-y-4 overflow-y-auto px-6 py-4">
        {submitError !== null && (
          <p role="alert" className="text-destructive text-sm">
            {submitError}
          </p>
        )}

        <div className="grid gap-4 sm:grid-cols-2">
          <div className="space-y-2">
            <Label htmlFor="tracker-kind">Type</Label>
            <Select value={values.kind} disabled={isEditing} onValueChange={(kind) => replace(withTrackerKind(values, kind as TrackerKind))}>
              <SelectTrigger id="tracker-kind" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {TRACKER_KIND_ORDER.map((kind) => (
                  <SelectItem key={kind} value={kind}>
                    <TrackerIcon kind={kind} />
                    {TRACKER_KINDS[kind].label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>

          <Field id="tracker-name" label="Name" error={errors.name} hint="Shown on the issue page.">
            <Input
              id="tracker-name"
              value={values.name}
              onChange={(event) => update({ name: event.target.value })}
              placeholder={spec.label}
              aria-invalid={errors.name !== null}
              aria-describedby={describedBy("tracker-name", errors.name, true)}
            />
          </Field>
        </div>

        {spec.target !== null && (
          <Field id="tracker-target" label={spec.target.label} error={errors.target} hint={spec.target.hint}>
            <Input
              id="tracker-target"
              value={values.target}
              onChange={(event) => update({ target: event.target.value })}
              placeholder={spec.target.placeholder}
              className="font-mono"
              autoComplete="off"
              spellCheck={false}
              aria-invalid={errors.target !== null}
              aria-describedby={describedBy("tracker-target", errors.target, spec.target.hint !== undefined)}
            />
          </Field>
        )}

        {spec.fields.map((field) => (
          <Field key={field.key} id={`tracker-${field.key}`} label={field.label} error={errors[field.key]} hint={field.hint}>
            <Input
              id={`tracker-${field.key}`}
              value={values[field.key]}
              onChange={(event) => update({ [field.key]: event.target.value })}
              placeholder={field.placeholder}
              autoComplete="off"
              spellCheck={false}
              aria-invalid={errors[field.key] !== null}
              aria-describedby={describedBy(`tracker-${field.key}`, errors[field.key], field.hint !== undefined)}
            />
          </Field>
        ))}

        <div className="space-y-2">
          <Field
            id="tracker-secret"
            label={spec.secret.label}
            error={errors.secret}
            hint={hasStoredSecret ? "Leave blank to keep the current one." : `${spec.secret.hint} Stored on the server and never shown again.`}
          >
            <Input
              id="tracker-secret"
              type="password"
              autoComplete="off"
              value={values.secret}
              disabled={values.removeSecret}
              onChange={(event) => update({ secret: event.target.value })}
              placeholder={hasStoredSecret ? "••••••••" : undefined}
              className="font-mono"
              aria-invalid={errors.secret !== null}
              aria-describedby={describedBy("tracker-secret", errors.secret, true)}
            />
          </Field>
          {hasStoredSecret && spec.secret.missing === null && (
            <CheckboxField
              id="tracker-remove-secret"
              label="Remove the saved token"
              checked={values.removeSecret}
              onChange={(removeSecret) => update({ removeSecret, secret: "" })}
            />
          )}
        </div>

        {spec.labels !== null && (
          <Field id="tracker-labels" label="Labels (optional)" error={errors.labels} hint={spec.labels.hint}>
            <Input
              id="tracker-labels"
              value={values.labels}
              onChange={(event) => update({ labels: event.target.value })}
              placeholder={spec.labels.placeholder}
              autoComplete="off"
              spellCheck={false}
              aria-invalid={errors.labels !== null}
              aria-describedby={describedBy("tracker-labels", errors.labels, true)}
            />
          </Field>
        )}

        {values.kind === "http" && <CustomTrackerFields values={values} errors={errors} onChange={update} />}

        {instance && (
          <ProjectScopeField
            allProjects={values.allProjects}
            projects={values.projects}
            error={errors.projects}
            onChange={(changes) => update(changes)}
          />
        )}

        <CheckboxField id="tracker-enabled" label="Enabled" checked={values.enabled} onChange={(enabled) => update({ enabled })} />
      </div>

      <DialogFooter>
        <Button type="button" variant="outline" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" disabled={submitting}>
          {submitting ? "Saving…" : isEditing ? "Save tracker" : "Add tracker"}
        </Button>
      </DialogFooter>
    </form>
  );
}
