import { useState, type FormEvent } from "react";
import { useNavigate } from "react-router-dom";

import { api } from "@/apiClient";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { messageFor } from "@/errors";
import { PlatformSelect } from "@/features/projects/PlatformSelect";
import { PLATFORMS, type Platform } from "@/features/projects/platforms";
import { ProjectIdentityEditor, validProjectEmoji } from "@/features/projects/ProjectIdentity";
import { useProjects } from "@/features/projects/ProjectsProvider";
import { MAX_SLUG_LENGTH, slugFromName } from "@/lib/projectSlug";

interface CreateProjectDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

export function CreateProjectDialog({ open, onOpenChange }: CreateProjectDialogProps) {
  const { storeProject } = useProjects();
  const navigate = useNavigate();
  const [slug, setSlug] = useState("");
  // Until the user types in the slug field, it is a suggestion that follows the
  // name; after that it is theirs, and a later name edit must not overwrite it.
  const [slugEdited, setSlugEdited] = useState(false);
  const [name, setName] = useState("");
  const [emoji, setEmoji] = useState("");
  const [image, setImage] = useState("");
  const [imageBusy, setImageBusy] = useState(false);
  const [platform, setPlatform] = useState<Platform>(PLATFORMS[0].value);
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setSubmitting(true);
    setError(null);
    try {
      const created = await api.createProject({ slug, name, platform, icon_emoji: emoji, icon_image: image });
      storeProject(created);
      setSlug("");
      setSlugEdited(false);
      setName("");
      setEmoji(""); setImage("");
      setPlatform(PLATFORMS[0].value);
      onOpenChange(false);
      // A project cannot receive events until it has a key, so that is the next
      // thing anyone creating one needs.
      void navigate(`/${created.slug}/settings/keys`);
    } catch (caught) {
      setError(messageFor(caught));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto">
        <form onSubmit={submit}>
          <DialogHeader>
            <DialogTitle>New project</DialogTitle>
            <DialogDescription>The slug appears in URLs and cannot be changed later.</DialogDescription>
          </DialogHeader>

          <div className="space-y-4 py-4">
            {error !== null && (
              <p role="alert" className="text-level-error text-sm">
                {error}
              </p>
            )}

            <div className="space-y-2">
              <Label htmlFor="project-name">Name</Label>
              <Input
                id="project-name"
                value={name}
                onChange={(event) => {
                  setName(event.target.value);
                  if (!slugEdited) {
                    setSlug(slugFromName(event.target.value));
                  }
                }}
                required
                autoFocus
              />
            </div>

            <div className="space-y-2">
              <Label htmlFor="project-slug">Slug</Label>
              <Input
                id="project-slug"
                value={slug}
                onChange={(event) => {
                  setSlug(event.target.value);
                  setSlugEdited(event.target.value !== "");
                }}
                required
                maxLength={MAX_SLUG_LENGTH}
                pattern="[a-z0-9]+(-[a-z0-9]+)*"
                title="Lowercase letters, digits and single hyphens"
                aria-describedby="project-slug-hint"
                className="font-mono"
              />
              <p id="project-slug-hint" className="text-muted-foreground text-xs">
                Lowercase letters, digits and hyphens.
              </p>
            </div>

            <ProjectIdentityEditor emoji={emoji} image={image} disabled={submitting} onBusyChange={setImageBusy} onChange={(nextEmoji, nextImage) => { setEmoji(nextEmoji); setImage(nextImage); }} />

            <div className="space-y-2">
              <Label htmlFor="project-platform">Platform</Label>
              <PlatformSelect id="project-platform" value={platform} onChange={setPlatform} />
            </div>
          </div>

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              Cancel
            </Button>
            <Button type="submit" disabled={submitting || imageBusy || !validProjectEmoji(emoji)}>
              {submitting ? "Creating…" : "Create project"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
