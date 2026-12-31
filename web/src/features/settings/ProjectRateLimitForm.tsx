import { useState, type FormEvent } from "react";

import type { Project } from "@/api";
import { api } from "@/apiClient";
import { SettingsCard } from "@/components/SettingsCard";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useSaveForm } from "@/hooks/useSaveForm";

import { parseProjectRateLimit } from "./projectRateLimit";

interface ProjectRateLimitFormProps {
  project: Project;
  editable: boolean;
  onSaved: (project: Project) => void;
}

function limitText(project: Project): string {
  return project.event_rate_limit_per_minute === null ? "" : String(project.event_rate_limit_per_minute);
}

export function ProjectRateLimitForm({ project, editable, onSaved }: ProjectRateLimitFormProps) {
  const [text, setText] = useState(limitText(project));
  const { submitting, error, saved, setError, touch, submit: save } = useSaveForm();

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const parsed = parseProjectRateLimit(text);
    if (!parsed.ok) {
      setError(parsed.error);
      return;
    }
    await save(async () => {
      const updated = await api.updateEventRateLimit(project.slug, parsed.value);
      setText(limitText(updated));
      onSaved(updated);
    });
  };

  return (
    <SettingsCard
      id="rate-limit"
      title="Project rate limit"
      description={
        <>
          Caps the events this project accepts across all of its keys, on top of each key's own limit. SDKs over the
          limit get <code>429</code> with <code>Retry-After</code> and back off.
        </>
      }
    >
      <form onSubmit={(event) => void submit(event)} className="space-y-4">
        <div className="space-y-2">
          <Label htmlFor="project-rate-limit">Events per minute</Label>
          <Input
            id="project-rate-limit"
            inputMode="numeric"
            value={text}
            disabled={!editable}
            placeholder="No limit"
            aria-describedby="project-rate-limit-hint"
            className="max-w-48"
            onChange={(event) => {
              setText(event.target.value);
              touch();
            }}
          />
          <p id="project-rate-limit-hint" className="text-muted-foreground text-sm">
            Up to this many events may also arrive at once after a quiet minute. Leave empty for no project-wide limit.
          </p>
        </div>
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
        {editable && (
          <Button type="submit" variant="outline" disabled={submitting}>
            {submitting ? "Saving…" : "Save rate limit"}
          </Button>
        )}
      </form>
    </SettingsCard>
  );
}
