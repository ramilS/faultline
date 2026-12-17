import type { TrackerIntegration } from "@/api";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { TrackerForm } from "@/features/settings/TrackerForm";

interface TrackerDialogProps {
  slug: string | null;
  open: boolean;
  integration: TrackerIntegration | null;
  onClose: () => void;
  onSaved: () => Promise<void>;
}

export function TrackerDialog({ slug, open, integration, onClose, onSaved }: TrackerDialogProps) {
  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) {
          onClose();
        }
      }}
    >
      {open && (
        <DialogContent className="flex max-h-[calc(100dvh-2rem)] flex-col sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>{integration === null ? "New issue tracker" : "Edit issue tracker"}</DialogTitle>
            <DialogDescription>Anyone who can read an issue can create a task here from its page.</DialogDescription>
          </DialogHeader>
          <TrackerForm slug={slug} integration={integration} onSaved={onSaved} onCancel={onClose} />
        </DialogContent>
      )}
    </Dialog>
  );
}
