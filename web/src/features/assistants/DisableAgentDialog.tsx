import type { Agent } from "@/api";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle
} from "@/components/ui/dialog";

interface DisableAgentDialogProps {
  /** The agent awaiting confirmation, or null when the dialog is closed. */
  target: Agent | null;
  onDisable: (agent: Agent) => void;
  onClose: () => void;
}

export function DisableAgentDialog({ target, onDisable, onClose }: DisableAgentDialogProps) {
  return (
    <Dialog open={target !== null} onOpenChange={(open) => !open && onClose()}>
      {target !== null && (
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Disable {target.name}?</DialogTitle>
            <DialogDescription>
              All its tokens are revoked at once and stay revoked: after you enable the agent again, it needs a new one.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button type="button" variant="destructive" onClick={() => onDisable(target)}>
              Disable agent
            </Button>
          </DialogFooter>
        </DialogContent>
      )}
    </Dialog>
  );
}
