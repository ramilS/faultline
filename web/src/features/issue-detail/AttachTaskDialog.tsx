import type { TrackerChoice } from "@/api";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";

import { AttachTaskForm } from "./AttachTaskForm";

interface AttachTaskDialogProps {
  open: boolean;
  trackers: readonly TrackerChoice[];
  onOpenChange: (open: boolean) => void;
  onAttach: (url: string, integrationId: number | null) => Promise<void>;
}

export function AttachTaskDialog({ open, trackers, onOpenChange, onAttach }: AttachTaskDialogProps) {
  const attachAndClose = async (url: string, integrationId: number | null) => {
    await onAttach(url, integrationId);
    onOpenChange(false);
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Attach an existing task</DialogTitle>
          <DialogDescription>Links a task you already have to this issue. Nothing changes in the tracker.</DialogDescription>
        </DialogHeader>
        <AttachTaskForm trackers={trackers} onAttach={attachAndClose} />
      </DialogContent>
    </Dialog>
  );
}
