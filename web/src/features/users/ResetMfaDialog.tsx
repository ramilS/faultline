import { useState } from "react";
import { toast } from "sonner";

import type { ManagedUser } from "@/api";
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

interface ResetMfaDialogProps {
  /** The user awaiting confirmation, or null when the dialog is closed. */
  target: ManagedUser | null;
  onClose: () => void;
  onReset: () => void;
}

export function ResetMfaDialog({ target, onClose, onReset }: ResetMfaDialogProps) {
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const close = () => {
    setError(null);
    onClose();
  };

  const reset = async (user: ManagedUser) => {
    setError(null);
    setSubmitting(true);
    try {
      await api.resetUserMfa(user.id);
      toast.success(`Two-factor authentication reset for ${user.email}.`);
      onReset();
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
            <DialogTitle>Reset two-factor authentication for {target.name}?</DialogTitle>
            <DialogDescription>
              <span className="font-mono break-all">{target.email}</span> will sign in with their password alone
              until they set up two-factor authentication again. Their authenticator and recovery codes stop working.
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
            <Button type="button" variant="destructive" disabled={submitting} onClick={() => void reset(target)}>
              {submitting ? "Resetting…" : "Reset"}
            </Button>
          </DialogFooter>
        </DialogContent>
      )}
    </Dialog>
  );
}
