import { useState, type FormEvent, type ReactNode } from "react";

import type { NotificationChannel, NotificationChannelKind, NotificationLevel, NotificationScope } from "@/api";
import { api } from "@/apiClient";
import { BrandIcon } from "@/components/BrandIcon";
import { Button } from "@/components/ui/button";
import { DialogFooter } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { messageFor } from "@/errors";
import { CheckboxField } from "@/features/settings/CheckboxField";
import { MuteRuleRows } from "@/features/settings/MuteRuleRows";
import { ProjectScopeField } from "@/features/settings/ProjectScopeField";
import { TagFilterRows } from "@/features/settings/TagFilterRows";
import {
  CHANNEL_KIND_ORDER,
  CHANNEL_KINDS,
  channelFormErrors,
  hasChannelFormError,
  initialChannelFormValues,
  MAX_THRESHOLD_COUNT,
  MAX_THRESHOLD_WINDOW_MINUTES,
  NO_CHANNEL_FORM_ERRORS,
  NOTIFICATION_LEVELS,
  TEMPLATE_VARIABLES,
  toChannelInput,
  type ChannelFormValues,
  type HeaderRow
} from "@/features/settings/notificationChannelFormModel";

interface NotificationChannelFormProps {
  /** null edits an instance-wide channel, which chooses the projects it serves. */
  slug: NotificationScope;
  /** null creates a channel; a channel edits it in place. */
  channel: NotificationChannel | null;
  onSaved: () => Promise<void>;
  onCancel: () => void;
}

export function NotificationChannelForm({ slug, channel, onSaved, onCancel }: NotificationChannelFormProps) {
  const isEditing = channel !== null;
  const instance = slug === null;
  const [values, setValues] = useState<ChannelFormValues>(() => initialChannelFormValues(channel));
  const [errors, setErrors] = useState(NO_CHANNEL_FORM_ERRORS);
  const [submitError, setSubmitError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const update = (changes: Partial<ChannelFormValues>) => {
    setValues((current) => ({ ...current, ...changes }));
    setErrors(NO_CHANNEL_FORM_ERRORS);
    setSubmitError(null);
  };

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const found = channelFormErrors(values, isEditing, instance);
    if (hasChannelFormError(found)) {
      setErrors(found);
      return;
    }
    const input = toChannelInput(values, isEditing, instance);
    setSubmitting(true);
    setSubmitError(null);
    try {
      if (channel === null) {
        await api.createNotificationChannel(slug, input);
      } else {
        await api.updateNotificationChannel(slug, channel.id, input);
      }
      await onSaved();
    } catch (caught) {
      setSubmitError(messageFor(caught));
    } finally {
      setSubmitting(false);
    }
  };

  const isTelegram = values.kind === "telegram";
  const spec = CHANNEL_KINDS[values.kind];
  const keepSecretHint = isEditing && channel.has_secret ? "Leave blank to keep the current one." : undefined;
  const storedProxy = isEditing ? channel.proxy : null;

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
            <Label htmlFor="channel-kind">Type</Label>
            <Select
              value={values.kind}
              disabled={isEditing}
              onValueChange={(value) =>
                update({
                  kind: value as NotificationChannelKind,
                  target: "",
                  secret: "",
                  proxy: "",
                  removeProxy: false,
                  telegramButtons: false,
                  bodyTemplate: "",
                  headers: []
                })
              }
            >
              <SelectTrigger id="channel-kind" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {CHANNEL_KIND_ORDER.map((kind) => (
                  <SelectItem key={kind} value={kind}>
                    <BrandIcon category="channel" value={kind} />
                    {CHANNEL_KINDS[kind].label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>

          <Field id="channel-name" label="Name" error={errors.name}>
            <Input
              id="channel-name"
              value={values.name}
              onChange={(event) => update({ name: event.target.value })}
              placeholder={isTelegram ? "Backend on-call" : "Incident bot"}
              aria-invalid={errors.name !== null}
              aria-describedby={errors.name === null ? undefined : "channel-name-error"}
            />
          </Field>
        </div>

        <Field id="channel-target" label={spec.targetLabel} error={errors.target} hint={spec.targetHint}>
          <Input
            id="channel-target"
            value={values.target}
            onChange={(event) => update({ target: event.target.value })}
            placeholder={spec.targetPlaceholder}
            className="font-mono"
            autoComplete="off"
            spellCheck={false}
            aria-invalid={errors.target !== null}
            aria-describedby={describedBy("channel-target", errors.target, spec.targetHint !== undefined)}
          />
        </Field>

        {values.kind === "zulip" && <ZulipFields values={values} error={errors.zulip} onChange={update} />}

        {spec.secret !== null && (
          <Field id="channel-secret" label={spec.secret.label} error={errors.secret} hint={keepSecretHint ?? spec.secret.hint}>
            <Input
              id="channel-secret"
              type="password"
              autoComplete="off"
              value={values.secret}
              onChange={(event) => update({ secret: event.target.value })}
              placeholder={keepSecretHint === undefined ? undefined : "••••••••"}
              className="font-mono"
              aria-invalid={errors.secret !== null}
              aria-describedby={describedBy("channel-secret", errors.secret, true)}
            />
          </Field>
        )}

        {values.kind === "webhook" && (
          <>
            <HeaderRows rows={values.headers} error={errors.headers} onChange={(headers) => update({ headers })} />
            <Field
              id="channel-body-template"
              label="Body template (optional)"
              error={null}
              hint={`Go text/template. Blank sends Faultline's JSON payload. Variables: ${TEMPLATE_VARIABLES}. {{json .Issue.Title}} writes a quoted JSON string; {{truncate 100 .Issue.Title}} shortens.`}
            >
              <textarea
                id="channel-body-template"
                value={values.bodyTemplate}
                onChange={(event) => update({ bodyTemplate: event.target.value })}
                rows={5}
                spellCheck={false}
                placeholder={'{"text": {{json .Text}}}'}
                className="border-input bg-background placeholder:text-muted-foreground focus-visible:ring-ring/50 w-full rounded-md border px-3 py-2 font-mono text-sm shadow-xs outline-none focus-visible:ring-[3px]"
                aria-describedby="channel-body-template-hint"
              />
            </Field>
          </>
        )}

        {isTelegram && (
          <div className="space-y-2">
            <Field
              id="channel-proxy"
              label="Proxy (optional)"
              error={errors.proxy}
              hint={
                storedProxy === null
                  ? "For servers that cannot reach api.telegram.org directly. http://, https://, socks5:// or socks5h://, with user:password@ if the proxy needs it. Blank connects directly."
                  : `Currently ${storedProxy}. Leave blank to keep it.`
              }
            >
              <Input
                id="channel-proxy"
                autoComplete="off"
                spellCheck={false}
                value={values.proxy}
                disabled={values.removeProxy}
                onChange={(event) => update({ proxy: event.target.value })}
                placeholder="socks5://user:password@proxy.example.com:1080"
                className="font-mono"
                aria-invalid={errors.proxy !== null}
                aria-describedby={describedBy("channel-proxy", errors.proxy, true)}
              />
            </Field>
            {storedProxy !== null && (
              <CheckboxField
                id="channel-remove-proxy"
                label="Remove the proxy and connect directly"
                checked={values.removeProxy}
                onChange={(checked) => update({ removeProxy: checked, proxy: "" })}
              />
            )}
            <CheckboxField
              id="channel-telegram-buttons"
              label="Resolve and Ignore buttons under each message"
              checked={values.telegramButtons}
              onChange={(checked) => update({ telegramButtons: checked })}
            />
            <p className="text-muted-foreground text-xs">
              A press counts only from a Telegram account linked to a Faultline user who can see the project. Faultline then
              reads this bot&apos;s updates, so the bot must not be used by anything else.
            </p>
          </div>
        )}

        <fieldset className="space-y-2">
          <legend className="text-sm font-medium">Notify about</legend>
          <CheckboxField
            id="channel-notify-new"
            label="New issues"
            checked={values.notifyNew}
            onChange={(checked) => update({ notifyNew: checked })}
          />
          <CheckboxField
            id="channel-notify-regression"
            label="Regressions — a resolved issue seen again, or an ignored one back"
            checked={values.notifyRegression}
            onChange={(checked) => update({ notifyRegression: checked })}
          />
          <CheckboxField
            id="channel-notify-threshold"
            label="Frequency — an issue receives many events in a short time"
            checked={values.notifyThreshold}
            onChange={(checked) => update({ notifyThreshold: checked })}
          />
          {values.notifyThreshold && (
            <div className="space-y-2 pl-6">
              <div className="grid gap-4 sm:grid-cols-2">
                <Field id="channel-threshold-count" label="Events" error={null}>
                  <Input
                    id="channel-threshold-count"
                    type="number"
                    inputMode="numeric"
                    min={1}
                    max={MAX_THRESHOLD_COUNT}
                    value={values.thresholdCount}
                    onChange={(event) => update({ thresholdCount: event.target.value })}
                    aria-invalid={errors.threshold !== null}
                    aria-describedby={describedBy("channel-threshold", errors.threshold, true)}
                  />
                </Field>
                <Field id="channel-threshold-window" label="Within (minutes)" error={null}>
                  <Input
                    id="channel-threshold-window"
                    type="number"
                    inputMode="numeric"
                    min={1}
                    max={MAX_THRESHOLD_WINDOW_MINUTES}
                    value={values.thresholdWindowMinutes}
                    onChange={(event) => update({ thresholdWindowMinutes: event.target.value })}
                    aria-invalid={errors.threshold !== null}
                    aria-describedby={describedBy("channel-threshold", errors.threshold, true)}
                  />
                </Field>
              </div>
              <p id="channel-threshold-hint" className="text-muted-foreground text-xs">
                Counts the issue's events in this channel's environments. At most one alert per issue per window.
              </p>
              {errors.threshold !== null && (
                <p id="channel-threshold-error" role="alert" className="text-destructive text-xs">
                  {errors.threshold}
                </p>
              )}
            </div>
          )}
          <CheckboxField
            id="channel-notify-resolved"
            label="Resolved — someone resolved the issue"
            checked={values.notifyResolved}
            onChange={(checked) => update({ notifyResolved: checked })}
          />
          <CheckboxField
            id="channel-notify-ignored"
            label="Ignored — someone ignored the issue"
            checked={values.notifyIgnored}
            onChange={(checked) => update({ notifyIgnored: checked })}
          />
          <CheckboxField
            id="channel-notify-unresolved"
            label="Unresolved — someone reopened the issue"
            checked={values.notifyUnresolved}
            onChange={(checked) => update({ notifyUnresolved: checked })}
          />
          <CheckboxField
            id="channel-notify-release"
            label="New release — the first event of a release"
            checked={values.notifyRelease}
            onChange={(checked) => update({ notifyRelease: checked })}
          />
          <CheckboxField
            id="channel-notify-spike"
            label="Event spike — spike protection started dropping a project's events"
            checked={values.notifySpike}
            onChange={(checked) => update({ notifySpike: checked })}
          />
          {errors.triggers !== null && (
            <p role="alert" className="text-destructive text-xs">
              {errors.triggers}
            </p>
          )}
        </fieldset>

        <div className="grid gap-4 sm:grid-cols-2">
          <div className="space-y-2">
            <Label htmlFor="channel-min-level">Minimum level</Label>
            <Select value={values.minLevel} onValueChange={(value) => update({ minLevel: value as NotificationLevel })}>
              <SelectTrigger id="channel-min-level" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {NOTIFICATION_LEVELS.map((level) => (
                  <SelectItem key={level} value={level}>
                    {level}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>

          <Field id="channel-environments" label="Environments" error={null} hint="Comma-separated. Blank means all.">
            <Input
              id="channel-environments"
              value={values.environments}
              onChange={(event) => update({ environments: event.target.value })}
              placeholder="production"
              className="font-mono"
              aria-describedby="channel-environments-hint"
            />
          </Field>
        </div>

        {instance && (
          <ProjectScopeField
            allProjects={values.allProjects}
            projects={values.projects}
            error={errors.projects}
            onChange={(changes) => update(changes)}
          />
        )}

        <TagFilterRows rows={values.tagFilters} error={errors.tagFilters} onChange={(tagFilters) => update({ tagFilters })} />

        <fieldset className="space-y-2">
          <legend className="text-sm font-medium">Mute rules (optional)</legend>
          <p className="text-muted-foreground text-xs">
            Issues whose field matches a pattern send nothing to this channel. Patterns are RE2 regular expressions searched
            anywhere in the value; prefix (?i) to ignore case.
          </p>
          <MuteRuleRows idPrefix="channel-mute" rows={values.muteRules} onChange={(muteRules) => update({ muteRules })} />
        </fieldset>

        <CheckboxField
          id="channel-enabled"
          label="Enabled"
          checked={values.enabled}
          onChange={(checked) => update({ enabled: checked })}
        />
      </div>

      <DialogFooter>
        <Button type="button" variant="outline" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" disabled={submitting}>
          {submitting ? "Saving…" : isEditing ? "Save channel" : "Add channel"}
        </Button>
      </DialogFooter>
    </form>
  );
}

interface ZulipFieldsProps {
  values: ChannelFormValues;
  error: string | null;
  onChange: (changes: Partial<ChannelFormValues>) => void;
}

function ZulipFields({ values, error, onChange }: ZulipFieldsProps) {
  return (
    <div className="space-y-2">
      <div className="grid gap-4 sm:grid-cols-3">
        <div className="space-y-2">
          <Label htmlFor="channel-bot-email">Bot email</Label>
          <Input
            id="channel-bot-email"
            value={values.botEmail}
            onChange={(event) => onChange({ botEmail: event.target.value })}
            placeholder="alerts-bot@example.zulipchat.com"
            autoComplete="off"
          />
        </div>
        <div className="space-y-2">
          <Label htmlFor="channel-stream">Stream</Label>
          <Input id="channel-stream" value={values.stream} onChange={(event) => onChange({ stream: event.target.value })} placeholder="ops" />
        </div>
        <div className="space-y-2">
          <Label htmlFor="channel-topic">Topic</Label>
          <Input id="channel-topic" value={values.topic} onChange={(event) => onChange({ topic: event.target.value })} />
        </div>
      </div>
      {error !== null && (
        <p role="alert" className="text-destructive text-xs">
          {error}
        </p>
      )}
    </div>
  );
}

interface HeaderRowsProps {
  rows: HeaderRow[];
  error: string | null;
  onChange: (rows: HeaderRow[]) => void;
}

function HeaderRows({ rows, error, onChange }: HeaderRowsProps) {
  const change = (index: number, changes: Partial<HeaderRow>) =>
    onChange(rows.map((row, at) => (at === index ? { ...row, ...changes } : row)));
  return (
    <fieldset className="space-y-2">
      <legend className="text-sm font-medium">Headers (optional)</legend>
      <p className="text-muted-foreground text-xs">
        Sent with every request, for example Authorization. Values are stored like the secret and never shown again; leave a
        saved one blank to keep it.
      </p>
      {rows.map((row, index) => (
        <div key={index} className="flex gap-2">
          <Input
            aria-label={`Header ${index + 1} name`}
            value={row.name}
            onChange={(event) => change(index, { name: event.target.value, stored: false })}
            placeholder="Authorization"
            className="font-mono"
            spellCheck={false}
          />
          <Input
            aria-label={`Header ${index + 1} value`}
            type="password"
            autoComplete="off"
            value={row.value}
            onChange={(event) => change(index, { value: event.target.value })}
            placeholder={row.stored ? "••••••••" : "Bearer …"}
            className="font-mono"
          />
          <Button type="button" variant="outline" onClick={() => onChange(rows.filter((_, at) => at !== index))}>
            Remove
          </Button>
        </div>
      ))}
      <Button type="button" variant="outline" size="sm" onClick={() => onChange([...rows, { name: "", value: "", stored: false }])}>
        Add header
      </Button>
      {error !== null && (
        <p role="alert" className="text-destructive text-xs">
          {error}
        </p>
      )}
    </fieldset>
  );
}

function describedBy(id: string, error: string | null, hasHint: boolean): string | undefined {
  const ids = [error === null ? null : `${id}-error`, hasHint ? `${id}-hint` : null].filter((value) => value !== null);
  return ids.length === 0 ? undefined : ids.join(" ");
}

interface FieldProps {
  id: string;
  label: string;
  error: string | null;
  hint?: string;
  children: ReactNode;
}

function Field({ id, label, error, hint, children }: FieldProps) {
  return (
    <div className="space-y-2">
      <Label htmlFor={id}>{label}</Label>
      {children}
      {hint !== undefined && (
        <p id={`${id}-hint`} className="text-muted-foreground text-xs">
          {hint}
        </p>
      )}
      {error !== null && (
        <p id={`${id}-error`} role="alert" className="text-destructive text-xs">
          {error}
        </p>
      )}
    </div>
  );
}
