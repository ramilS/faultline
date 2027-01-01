import { useState } from "react";

import type { ArtifactType, ProjectArtifact } from "@/api";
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
import { artifactIdentifier } from "@/features/settings/artifactIdentifier";

const CONSEQUENCE: Record<ArtifactType, string> = {
  source_map: "Stack traces that need this source map show the generated code again.",
  proguard_mapping: "Crashes of this build show obfuscated names again.",
  native_debug_file:
    "Crashes of this build lose the function names and lines this file gives them. Grouping uses those names too, so new crashes may open new issues."
};

interface DeleteArtifactDialogProps {
  slug: string;
  target: ProjectArtifact | null;
  onClose: () => void;
  onDeleted: (deleted: ProjectArtifact) => Promise<void>;
}

export function DeleteArtifactDialog({ slug, target, onClose, onDeleted }: DeleteArtifactDialogProps) {
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const close = () => {
    setError(null);
    onClose();
  };

  const remove = async (artifact: ProjectArtifact) => {
    setError(null);
    setSubmitting(true);
    try {
      await api.deleteArtifact(slug, artifact.type, artifact.id);
      await onDeleted(artifact);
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
            <DialogTitle>Delete this file?</DialogTitle>
            <DialogDescription>
              <code className="break-all">{artifactIdentifier(target)}</code>
              {target.releases.length > 0 && <> ({target.releases.join(", ")})</>} will be deleted.{" "}
              {CONSEQUENCE[target.type]} Uploading the file again brings them back.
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
              {submitting ? "Deleting…" : "Delete file"}
            </Button>
          </DialogFooter>
        </DialogContent>
      )}
    </Dialog>
  );
}
