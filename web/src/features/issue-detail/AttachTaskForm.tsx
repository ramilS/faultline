import { useState, type FormEvent } from "react";

import type { TrackerChoice } from "@/api";
import { TrackerIcon } from "@/components/TrackerIcon";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { messageFor } from "@/errors";
import { webUrl } from "@/lib/linkify";

const OTHER_TRACKER = "other";

interface AttachTaskFormProps {
  trackers: readonly TrackerChoice[];
  onAttach: (url: string, integrationId: number | null) => Promise<void>;
}

export function AttachTaskForm({ trackers, onAttach }: AttachTaskFormProps) {
  const [url, setUrl] = useState("");
  const [tracker, setTracker] = useState(OTHER_TRACKER);
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const trimmed = url.trim();
    if (webUrl(trimmed) === null) {
      setError("Enter the task's http:// or https:// URL.");
      return;
    }
    setSubmitting(true);
    setError(null);
    try {
      await onAttach(trimmed, tracker === OTHER_TRACKER ? null : Number(tracker));
    } catch (caught) {
      setError(messageFor(caught));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <form onSubmit={submit} noValidate className="space-y-4">
      {trackers.length > 0 && (
        <div className="space-y-2">
          <Label htmlFor="attach-task-tracker">Tracker</Label>
          <Select value={tracker} onValueChange={setTracker}>
            <SelectTrigger id="attach-task-tracker" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={OTHER_TRACKER}>Another tracker</SelectItem>
              {trackers.map((choice) => (
                <SelectItem key={choice.id} value={String(choice.id)}>
                  <TrackerIcon kind={choice.kind} icon={choice.icon} />
                  {choice.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      )}
      <div className="space-y-2">
        <Label htmlFor="attach-task-url">Task URL</Label>
        <div className="flex gap-2">
          <Input
            id="attach-task-url"
            type="url"
            value={url}
            onChange={(event) => {
              setUrl(event.target.value);
              setError(null);
            }}
            placeholder="https://tracker.example.com/issue/SHOP-42"
            autoComplete="off"
            spellCheck={false}
            aria-invalid={error !== null}
            aria-describedby={error === null ? undefined : "attach-task-url-error"}
          />
          <Button type="submit" disabled={submitting}>
            {submitting ? "Attaching…" : "Attach"}
          </Button>
        </div>
        {error !== null && (
          <p id="attach-task-url-error" role="alert" className="text-destructive text-xs">
            {error}
          </p>
        )}
      </div>
    </form>
  );
}
