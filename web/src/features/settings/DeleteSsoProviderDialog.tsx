import { useState } from "react";

import type { SsoProvider } from "@/api";
import { api } from "@/apiClient";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { messageFor } from "@/errors";

interface DeleteSsoProviderDialogProps {
  target: SsoProvider | null;
  onClose: () => void;
  onDeleted: () => Promise<void>;
}

export function DeleteSsoProviderDialog({ target, onClose, onDeleted }: DeleteSsoProviderDialogProps) {
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const close = () => {
    setError(null);
    onClose();
  };

  const remove = async (provider: SsoProvider) => {
    setError(null);
    setSubmitting(true);
    try {
      await api.deleteSsoProvider(provider.slug);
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
            <DialogTitle>Delete {target.name}?</DialogTitle>
            <DialogDescription>
              Its sign-in button disappears and the accounts linked through it are unlinked. The accounts stay; their
              members sign in with another provider or a password. Adding the provider again links them anew by email
              only if link by email is on.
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
              {submitting ? "Deleting…" : "Delete provider"}
            </Button>
          </DialogFooter>
        </DialogContent>
      )}
    </Dialog>
  );
}
