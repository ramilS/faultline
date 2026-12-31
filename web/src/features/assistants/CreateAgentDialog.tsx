import { Plus } from "lucide-react";
import { useCallback, useState, type FormEvent } from "react";

import type { Project } from "@/api";
import { api } from "@/apiClient";
import { ErrorState } from "@/components/ErrorState";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { messageFor } from "@/errors";
import { toggleSelection } from "@/features/groups/memberSelection";
import { useAsyncResource } from "@/hooks/useAsyncResource";

/** The server's limit on an agent's name. */
const MAX_NAME_LENGTH = 60;

interface CreateAgentDialogProps {
  onCreated: () => void;
}

export function CreateAgentDialog({ onCreated }: CreateAgentDialogProps) {
  const [open, setOpen] = useState(false);
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button size="sm" className="shrink-0">
          <Plus aria-hidden="true" />
          New agent
        </Button>
      </DialogTrigger>
      {open && (
        <DialogContent>
          <CreateAgentForm
            onCreated={() => {
              setOpen(false);
              onCreated();
            }}
            onCancel={() => setOpen(false)}
          />
        </DialogContent>
      )}
    </Dialog>
  );
}

interface CreateAgentFormProps {
  onCreated: () => void;
  onCancel: () => void;
}

function CreateAgentForm({ onCreated, onCancel }: CreateAgentFormProps) {
  const projects = useAsyncResource<Project[]>(useCallback(() => api.listProjects(), []));
  const [name, setName] = useState("");
  const [selected, setSelected] = useState<number[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const trimmed = name.trim();
    if (trimmed === "") {
      setError("Name the agent for the job it does.");
      return;
    }
    if (trimmed.length > MAX_NAME_LENGTH) {
      setError(`Keep the name to ${MAX_NAME_LENGTH} characters.`);
      return;
    }
    if (selected.length === 0) {
      setError("Choose at least one project.");
      return;
    }
    setError(null);
    setSubmitting(true);
    try {
      await api.createAgent(trimmed, selected);
      onCreated();
    } catch (caught) {
      setError(messageFor(caught));
      setSubmitting(false);
    }
  };

  return (
    <form onSubmit={(event) => void submit(event)} noValidate className="space-y-4">
      <DialogHeader>
        <DialogTitle>New agent</DialogTitle>
        <DialogDescription>
          It reads only the projects you choose here. Faultline puts it into a group of its own, where you can change them later.
        </DialogDescription>
      </DialogHeader>
      <div className="space-y-2">
        <Label htmlFor="agent-name">Name</Label>
        <Input id="agent-name" value={name} autoFocus placeholder="Triage bot" onChange={(event) => setName(event.target.value)} />
      </div>
      <fieldset className="space-y-2">
        <legend className="text-sm font-medium">Projects</legend>
        {projects.state.status === "loading" && <Skeleton className="h-8 w-full" />}
        {projects.state.status === "failed" && (
          <ErrorState message={projects.state.message} onRetry={() => void projects.reload()} />
        )}
        {projects.state.status === "ready" && (
          <div className="max-h-60 space-y-1 overflow-y-auto">
            {projects.state.value.length === 0 && (
              <p className="text-muted-foreground text-sm">There are no projects yet.</p>
            )}
            {projects.state.value.map((project) => (
              <label key={project.id} className="hover:bg-accent/40 flex items-center gap-2 rounded-md px-2 py-1.5 text-sm">
                <Checkbox
                  checked={selected.includes(project.id)}
                  onCheckedChange={() => setSelected((current) => toggleSelection(current, project.id))}
                  aria-label={`Include ${project.name}`}
                />
                <span className="truncate font-medium">{project.name}</span>
                <span className="text-muted-foreground truncate font-mono text-xs">{project.slug}</span>
              </label>
            ))}
          </div>
        )}
      </fieldset>
      {error !== null && (
        <p role="alert" className="text-destructive text-sm">
          {error}
        </p>
      )}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" disabled={submitting}>
          {submitting ? "Creating…" : "Create agent"}
        </Button>
      </DialogFooter>
    </form>
  );
}
