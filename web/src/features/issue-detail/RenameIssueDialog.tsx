import { useState, type FormEvent } from "react";

import type { IssueSummary } from "@/api";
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
import { issueTitle } from "@/lib/issueLabels";

export const MAX_CUSTOM_TITLE_LENGTH = 255;
const TITLE_INPUT_ID = "rename-issue-title";

interface RenameIssueDialogProps {
  issue: IssueSummary;
  open: boolean;
  pending: boolean;
  onOpenChange: (open: boolean) => void;
  /** "" resets the issue to its computed title. */
  onRename: (title: string) => void;
}

export function RenameIssueDialog({ issue, open, pending, onOpenChange, onRename }: RenameIssueDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        {open && <RenameForm issue={issue} pending={pending} onCancel={() => onOpenChange(false)} onRename={onRename} />}
      </DialogContent>
    </Dialog>
  );
}

function RenameForm({
  issue,
  pending,
  onCancel,
  onRename
}: {
  issue: IssueSummary;
  pending: boolean;
  onCancel: () => void;
  onRename: (title: string) => void;
}) {
  const [title, setTitle] = useState(issueTitle(issue));
  const trimmed = title.trim();
  const renamed = issue.custom_title !== "";

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (trimmed !== "") {
      onRename(trimmed);
    }
  };

  return (
    <form onSubmit={submit} className="space-y-4">
      <DialogHeader>
        <DialogTitle>Rename issue</DialogTitle>
        <DialogDescription>
          The new title is shown in the issue list, here, in notifications and to AI assistants. Search finds the issue by
          both titles.
        </DialogDescription>
      </DialogHeader>
      <div className="space-y-2">
        <Label htmlFor={TITLE_INPUT_ID}>Title</Label>
        <Input
          id={TITLE_INPUT_ID}
          value={title}
          maxLength={MAX_CUSTOM_TITLE_LENGTH}
          autoFocus
          onChange={(event) => setTitle(event.target.value)}
        />
        {renamed && <p className="text-muted-foreground text-xs break-words">Original title: {issue.title}</p>}
      </div>
      <DialogFooter className="gap-2">
        {renamed && (
          <Button type="button" variant="outline" disabled={pending} onClick={() => onRename("")} className="sm:mr-auto">
            Reset to original
          </Button>
        )}
        <Button type="button" variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" disabled={pending || trimmed === ""}>
          Save
        </Button>
      </DialogFooter>
    </form>
  );
}
