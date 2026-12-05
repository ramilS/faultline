import { useState } from "react";

import { api } from "@/apiClient";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle
} from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import { messageFor } from "@/errors";

import { deleteIssueSelection, deletionConfirmation, type IssueDeletion } from "./issueDeletion";

interface DeleteIssuesDialogProps {
  deletion: IssueDeletion | null;
  alternative?: { deletion: IssueDeletion; label: string } | null;
  onClose: () => void;
  onDeleted: (deleted: number) => void;
}

export function DeleteIssuesDialog({ deletion, alternative = null, onClose, onDeleted }: DeleteIssuesDialogProps) {
  const [useAlternative, setUseAlternative] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const close = () => {
    setUseAlternative(false);
    setError(null);
    onClose();
  };

  const chosen = useAlternative && alternative !== null ? alternative.deletion : deletion;

  const remove = async (target: IssueDeletion) => {
    setError(null);
    setSubmitting(true);
    try {
      const deleted = await deleteIssueSelection(api, target);
      setUseAlternative(false);
      onDeleted(deleted);
    } catch (caught) {
      setError(messageFor(caught));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Dialog
      open={deletion !== null}
      onOpenChange={(next) => {
        if (!next && !submitting) {
          close();
        }
      }}
    >
      {chosen !== null && (
        <DialogContent>
          <DialogHeader>
            <DialogTitle>
              {chosen.kind === "selected" && chosen.ids.length === 1 ? "Delete this issue?" : "Delete these issues?"}
            </DialogTitle>
            <DialogDescription>{deletionConfirmation(chosen)}</DialogDescription>
          </DialogHeader>

          {alternative !== null && (
            <div className="flex items-start gap-3">
              <Checkbox
                id="delete-matching"
                checked={useAlternative}
                disabled={submitting}
                onCheckedChange={(checked) => setUseAlternative(checked === true)}
              />
              <Label htmlFor="delete-matching" className="font-normal">
                {alternative.label}
              </Label>
            </div>
          )}

          {error !== null && (
            <p role="alert" className="text-destructive text-sm">
              {error}
            </p>
          )}

          <DialogFooter>
            <Button type="button" variant="outline" disabled={submitting} onClick={close}>
              Cancel
            </Button>
            <Button type="button" variant="destructive" disabled={submitting} onClick={() => void remove(chosen)}>
              {submitting ? "Deleting…" : "Delete"}
            </Button>
          </DialogFooter>
        </DialogContent>
      )}
    </Dialog>
  );
}
