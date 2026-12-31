import { useState, type FormEvent } from "react";

import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { messageFor } from "@/errors";

const NAME_MAX_LENGTH = 100;

interface ChangeNameDialogProps {
  title: string;
  currentName: string;
  onSave: (name: string) => Promise<void>;
  onClose: () => void;
}

export function ChangeNameDialog({ title, currentName, onSave, onClose }: ChangeNameDialogProps) {
  const [name, setName] = useState(currentName);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const trimmed = name.trim();

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setError(null);
    setSaving(true);
    try {
      await onSave(trimmed);
      onClose();
    } catch (caught) {
      setError(messageFor(caught));
      setSaving(false);
    }
  };

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-md">
        <form className="space-y-4" onSubmit={(event) => void submit(event)}>
          <DialogHeader>
            <DialogTitle className="break-words">{title}</DialogTitle>
            <DialogDescription>Everyone who works on the same issues sees this name.</DialogDescription>
          </DialogHeader>
          <div className="space-y-2">
            <Label htmlFor="change-name">Name</Label>
            <Input
              id="change-name"
              value={name}
              maxLength={NAME_MAX_LENGTH}
              onChange={(event) => setName(event.target.value)}
              aria-invalid={error !== null}
              aria-describedby={error === null ? undefined : "change-name-error"}
              autoFocus
            />
            {error !== null && (
              <p id="change-name-error" role="alert" className="text-destructive text-sm">
                {error}
              </p>
            )}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" disabled={saving || trimmed === "" || trimmed === currentName}>
              {saving ? "Saving…" : "Save"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
