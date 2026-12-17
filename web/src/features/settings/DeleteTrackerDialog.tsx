import { useState } from "react";

import type { TrackerIntegration } from "@/api";
import { api } from "@/apiClient";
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

interface DeleteTrackerDialogProps {
  slug: string | null;
  target: TrackerIntegration | null;
  onClose: () => void;
  onDeleted: () => Promise<void>;
}

export function DeleteTrackerDialog({ slug, target, onClose, onDeleted }: DeleteTrackerDialogProps) {
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const close = () => {
    setError(null);
    onClose();
  };

  const remove = async (integration: TrackerIntegration) => {
    setError(null);
    setSubmitting(true);
    try {
      await api.deleteTrackerIntegration(slug, integration.id);
      await onDeleted();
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
            <DialogTitle>Delete this issue tracker?</DialogTitle>
            <DialogDescription>
              No more tasks can be created in <span className="font-medium">{target.name}</span>. Existing tasks and their
              links on issues stay. To pause it instead, edit it and turn it off.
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
            <Button type="button" variant="destructive" disabled={submitting} onClick={() => void remove(target)}>
              {submitting ? "Deleting…" : "Delete tracker"}
            </Button>
          </DialogFooter>
        </DialogContent>
      )}
    </Dialog>
  );
}
