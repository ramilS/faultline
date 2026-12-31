import { useCallback, useState, type FormEvent } from "react";

import type { Spike, SpikeProtection } from "@/api";
import { api } from "@/apiClient";
import { ErrorState } from "@/components/ErrorState";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { useAsyncResource } from "@/hooks/useAsyncResource";
import { useSaveForm } from "@/hooks/useSaveForm";

import {
  describeLimit,
  eventsPerHour,
  parseSpikeProtection,
  spikeProtectionFormValues,
  type SpikeProtectionFormValues,
  type SpikeProtectionMode
} from "./spikeProtection";

interface SpikeProtectionFormProps {
  slug: string;
}

export function SpikeProtectionForm({ slug }: SpikeProtectionFormProps) {
  const { state, reload, replace } = useAsyncResource<SpikeProtection>(
    useCallback(() => api.getSpikeProtection(slug), [slug])
  );

  return (
    <section
      id="spike-protection"
      aria-labelledby="spike-protection-title"
      className="max-w-2xl space-y-4 border-t pt-6"
    >
      <div className="space-y-1">
        <h2 id="spike-protection-title" className="text-base font-semibold">
          Spike protection
        </h2>
        <p className="text-muted-foreground text-sm">
          Drops this project's error events above a multiple of its usual hourly rate, averaged over the last week. SDKs
          over the limit get <code>429</code> and back off; channels that notify about event spikes hear once per spike.
        </p>
      </div>
      {state.status === "loading" && <Skeleton className="h-40 w-full" />}
      {state.status === "failed" && <ErrorState message={state.message} onRetry={() => void reload()} />}
      {state.status === "ready" && (
        <SpikeProtectionEditor key={slug} slug={slug} protection={state.value} onSaved={replace} />
      )}
    </section>
  );
}

interface SpikeProtectionEditorProps {
  slug: string;
  protection: SpikeProtection;
  onSaved: (protection: SpikeProtection) => void;
}

function defaultLabel(protection: SpikeProtection): string {
  return `Default for all projects (${protection.defaults.enabled ? "on" : "off"})`;
}

function SpikeProtectionEditor({ slug, protection, onSaved }: SpikeProtectionEditorProps) {
  const [values, setValues] = useState<SpikeProtectionFormValues>(() => spikeProtectionFormValues(protection));
  const { submitting, error, saved, setError, touch, submit: save } = useSaveForm();

  const update = (changes: Partial<SpikeProtectionFormValues>) => {
    setValues((current) => ({ ...current, ...changes }));
    touch();
  };

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const parsed = parseSpikeProtection(values);
    if (!parsed.ok) {
      setError(parsed.error);
      return;
    }
    await save(async () => {
      const updated = await api.updateSpikeProtection(slug, parsed.input);
      setValues(spikeProtectionFormValues(updated));
      onSaved(updated);
    });
  };

  const active = protection.spikes.find((spike) => spike.active);

  return (
    <>
      <form onSubmit={(event) => void submit(event)} className="space-y-4">
        <dl className="grid gap-x-4 gap-y-1 text-sm sm:grid-cols-[auto_1fr]">
          <dt className="text-muted-foreground">Status</dt>
          <dd>
            {!protection.effective.enabled ? (
              "Off"
            ) : active !== undefined ? (
              <Badge variant="destructive">Dropping events</Badge>
            ) : (
              "On"
            )}
          </dd>
          <dt className="text-muted-foreground">Limit</dt>
          <dd>{describeLimit(protection)}</dd>
          <dt className="text-muted-foreground">Last hour</dt>
          <dd>{protection.events_last_hour.toLocaleString("en-US")} accepted</dd>
        </dl>

        <div className="grid gap-4 sm:grid-cols-3">
          <div className="space-y-2">
            <Label htmlFor="spike-protection-mode">Protection</Label>
            <Select value={values.mode} onValueChange={(value) => update({ mode: value as SpikeProtectionMode })}>
              <SelectTrigger id="spike-protection-mode" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="default">{defaultLabel(protection)}</SelectItem>
                <SelectItem value="on">On</SelectItem>
                <SelectItem value="off">Off</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-2">
            <Label htmlFor="spike-protection-multiplier">Multiple of usual rate</Label>
            <Input
              id="spike-protection-multiplier"
              inputMode="numeric"
              value={values.multiplier}
              placeholder={`Default: ${protection.defaults.multiplier}`}
              onChange={(event) => update({ multiplier: event.target.value })}
            />
          </div>
          <div className="space-y-2">
            <Label htmlFor="spike-protection-floor">Minimum, events an hour</Label>
            <Input
              id="spike-protection-floor"
              inputMode="numeric"
              value={values.floorPerHour}
              placeholder={`Default: ${protection.defaults.floor_per_hour.toLocaleString("en-US")}`}
              onChange={(event) => update({ floorPerHour: event.target.value })}
            />
          </div>
        </div>
        <p className="text-muted-foreground text-sm">
          The limit is never below the minimum, which alone applies until the project has a day of history. Leave a
          field empty to follow the instance default.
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
          {submitting ? "Saving…" : "Save spike protection"}
        </Button>
      </form>
      {protection.spikes.length > 0 && <SpikeList spikes={protection.spikes} />}
    </>
  );
}

function SpikeList({ spikes }: { spikes: readonly Spike[] }) {
  return (
    <div className="space-y-2">
      <h3 className="text-sm font-medium">Recent spikes</h3>
      <ul className="divide-y rounded-md border text-sm">
        {spikes.map((spike) => (
          <li key={spike.started_at} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
            <span>
              {new Date(spike.started_at).toLocaleString()}
              {" – "}
              {spike.active ? "ongoing" : new Date(spike.ended_at ?? spike.last_dropped_at).toLocaleString()}
            </span>
            <span className="text-muted-foreground">
              {spike.dropped.toLocaleString("en-US")} dropped above {eventsPerHour(spike.limit_per_hour)}
            </span>
          </li>
        ))}
      </ul>
    </div>
  );
}
