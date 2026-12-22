import { useState, type FormEvent } from "react";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

const VERSION_INPUT_ID = "resolve-in-version";

interface ResolveInVersionDialogProps {
  open: boolean;
  pending: boolean;
  onOpenChange: (open: boolean) => void;
  onResolve: (version: string) => void;
}

export function ResolveInVersionDialog({ open, pending, onOpenChange, onResolve }: ResolveInVersionDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        {open && <VersionForm pending={pending} onCancel={() => onOpenChange(false)} onResolve={onResolve} />}
      </DialogContent>
    </Dialog>
  );
}

function VersionForm({
  pending,
  onCancel,
  onResolve
}: {
  pending: boolean;
  onCancel: () => void;
  onResolve: (version: string) => void;
}) {
  const [version, setVersion] = useState("");
  const trimmed = version.trim();

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (trimmed !== "") {
      onResolve(trimmed);
    }
  };

  return (
    <form onSubmit={submit} className="space-y-4">
      <DialogHeader>
        <DialogTitle>Resolve in a version</DialogTitle>
        <DialogDescription>
          Events from older versions keep the issue resolved. An event from this version or a newer one reopens it.
        </DialogDescription>
      </DialogHeader>
      <div className="space-y-2">
        <Label htmlFor={VERSION_INPUT_ID}>Version with the fix</Label>
        <Input
          id={VERSION_INPUT_ID}
          value={version}
          placeholder="0.5.2"
          autoFocus
          onChange={(event) => setVersion(event.target.value)}
        />
      </div>
      <DialogFooter className="gap-2">
        <Button type="button" variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" disabled={pending || trimmed === ""}>
          Resolve
        </Button>
      </DialogFooter>
    </form>
  );
}
