import { useState } from "react";

import type { TrackerLink } from "@/api";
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

import { taskLabel, taskPlace } from "./taskLinks";

interface UnlinkTaskDialogProps {
  target: TrackerLink | null;
  onClose: () => void;
  onUnlink: (link: TrackerLink) => Promise<void>;
}

export function UnlinkTaskDialog({ target, onClose, onUnlink }: UnlinkTaskDialogProps) {
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const close = () => {
    setError(null);
    onClose();
  };

  const unlink = async (link: TrackerLink) => {
    setError(null);
    setSubmitting(true);
    try {
      await onUnlink(link);
      close();
    } catch (caught) {
      setError(messageFor(caught));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Dialog
      open={target !== null}
      onOpenChange={(next) => {
        if (!next) {
          close();
        }
      }}
    >
      {target !== null && (
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Unlink this task?</DialogTitle>
            <DialogDescription>
              <span className="font-medium break-all">{taskLabel(target)}</span> no longer shows on this issue. The task itself
              stays in {taskPlace(target)}.
            </DialogDescription>
          </DialogHeader>

          {error !== null && (
            <p role="alert" className="text-destructive text-sm">
              {error}
            </p>
          )}

          <DialogFooter>
            <Button type="button" variant="outline" onClick={close}>
              Cancel
            </Button>
            <Button type="button" variant="destructive" disabled={submitting} onClick={() => void unlink(target)}>
              {submitting ? "Unlinking…" : "Unlink task"}
            </Button>
          </DialogFooter>
        </DialogContent>
      )}
    </Dialog>
  );
}
