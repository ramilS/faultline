import { useState } from "react";

import type { TrackerChoice, TrackerLink } from "@/api";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle
} from "@/components/ui/dialog";
import { messageFor } from "@/errors";

import { AttachTaskForm } from "./AttachTaskForm";
import { taskPlace, type TaskFailure } from "./taskLinks";
import type { UnsettledTask } from "./useIssueTasks";

interface UnsettledTaskDialogProps {
  task: UnsettledTask | null;
  integrations: readonly TrackerChoice[];
  onClose: () => void;
  onCreate: (tracker: TrackerChoice, interrupted: TrackerLink | null) => Promise<void>;
  onAttach: (url: string, integrationId: number | null, interrupted: TrackerLink | null) => Promise<void>;
  onRemove: (link: TrackerLink) => Promise<void>;
}

export function UnsettledTaskDialog({ task, integrations, onClose, onCreate, onAttach, onRemove }: UnsettledTaskDialogProps) {
  return (
    <Dialog
      open={task !== null}
      onOpenChange={(next) => {
        if (!next) {
          onClose();
        }
      }}
    >
      {task !== null && (
        <DialogContent>
          <UnsettledTaskContent
            task={task}
            integrations={integrations}
            onClose={onClose}
            onCreate={onCreate}
            onAttach={onAttach}
            onRemove={onRemove}
          />
        </DialogContent>
      )}
    </Dialog>
  );
}

function UnsettledTaskContent({
  task,
  integrations,
  onClose,
  onCreate,
  onAttach,
  onRemove
}: UnsettledTaskDialogProps & { task: UnsettledTask }) {
  const interrupted = task.kind === "interrupted" ? task.link : null;
  const trackerId = task.kind === "interrupted" ? task.link.integration_id : task.tracker.id;
  const tracker = integrations.find((candidate) => candidate.id === trackerId) ?? null;
  const mayExist = task.kind === "interrupted" || task.failure.mayExist;

  return (
    <>
      <DialogHeader>
        <DialogTitle>{mayExist ? "The task may already exist" : "The task was not created"}</DialogTitle>
        <DialogDescription>{explanation(task)}</DialogDescription>
      </DialogHeader>

      {task.kind === "failed" && <FailureDetails failure={task.failure} />}

      {mayExist && <AttachTaskForm trackers={[]} onAttach={(url) => onAttach(url, tracker?.id ?? null, interrupted)} />}

      <DialogFooter>
        {interrupted === null ? (
          <Button type="button" variant="outline" onClick={onClose}>
            Close
          </Button>
        ) : (
          <RemoveButton onRemove={() => onRemove(interrupted)} />
        )}
        {tracker !== null && (
          <Button type="button" variant={mayExist ? "outline" : "default"} onClick={() => void onCreate(tracker, interrupted)}>
            {mayExist ? "Create again" : "Try again"}
          </Button>
        )}
      </DialogFooter>
    </>
  );
}

function explanation(task: UnsettledTask): string {
  if (task.kind === "interrupted") {
    return `Creating a task in ${taskPlace(task.link)} was interrupted before the answer arrived. Look for the task there and attach it by its URL; creating again can leave two.`;
  }
  const place = task.tracker.name;
  return task.failure.mayExist
    ? `${place} did not confirm the task. Look for it there and attach it by its URL; creating again can leave two.`
    : `Nothing was created in ${place}.`;
}

function FailureDetails({ failure }: { failure: TaskFailure }) {
  return (
    <div className="min-w-0 space-y-2 text-sm">
      <p role="alert" className="text-destructive break-words">
        {failure.message}
      </p>
      {failure.reply !== "" && (
        <details>
          <summary className="text-muted-foreground cursor-pointer text-xs">The tracker&apos;s answer</summary>
          <pre className="bg-muted mt-1 max-h-48 overflow-auto rounded p-2 font-mono text-xs break-all whitespace-pre-wrap">{failure.reply}</pre>
        </details>
      )}
    </div>
  );
}

function RemoveButton({ onRemove }: { onRemove: () => Promise<void> }) {
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const remove = async () => {
    setSubmitting(true);
    setError(null);
    try {
      await onRemove();
    } catch (caught) {
      setError(messageFor(caught));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <>
      {error !== null && (
        <p role="alert" className="text-destructive self-center text-xs">
          {error}
        </p>
      )}
      <Button type="button" variant="outline" disabled={submitting} onClick={() => void remove()}>
        {submitting ? "Removing…" : "Remove notice"}
      </Button>
    </>
  );
}
