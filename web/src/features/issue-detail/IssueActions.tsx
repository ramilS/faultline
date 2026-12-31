import { ChevronDown, CircleCheck, CircleDot, Ellipsis, GitMerge, Pencil, Tag, Trash2 } from "lucide-react";
import { useState, type ReactNode } from "react";
import { toast } from "sonner";

import type { IgnoreCondition, IssueChanges, IssueDetail, IssueSummary } from "@/api";
import { api } from "@/apiClient";
import { IgnoreMenu } from "@/components/IgnoreMenu";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { messageFor } from "@/errors";
import { useSession } from "@/features/auth/SessionProvider";
import { DeleteIssuesDialog } from "@/features/issues/DeleteIssuesDialog";

import { AssigneeMenu } from "./AssigneeMenu";
import { CopyButton } from "./CopyButton";
import { DigestLinkDialog } from "./DigestLinkDialog";
import { MergeDialog } from "./MergeDialog";
import { RenameIssueDialog } from "./RenameIssueDialog";
import { ResolveInVersionDialog } from "./ResolveInVersionDialog";

interface IssueActionsProps {
  issue: IssueSummary;
  slug: string;
  selectedEventId: string | null;
  /** Receives the server's updated issue so the page never guesses the result. */
  onChanged: (detail: IssueDetail) => void;
  onMerged: (targetId: number) => void;
  onDeleted: () => void;
}

export function IssueActions({ issue, slug, selectedEventId, onChanged, onMerged, onDeleted }: IssueActionsProps) {
  const { session } = useSession();
  const [pending, setPending] = useState(false);
  const [mergeOpen, setMergeOpen] = useState(false);
  const [linkOpen, setLinkOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [renameOpen, setRenameOpen] = useState(false);
  const [resolveInOpen, setResolveInOpen] = useState(false);

  // The page renders inside RequireSession, so the signed-in user is already
  // resolved; re-probing /auth/me here would be a redundant request.
  const currentUserId = session.state === "authenticated" ? session.user.id : null;
  const isOwner = session.state === "authenticated" && session.user.role === "owner";

  const apply = async (changes: IssueChanges, successMessage: string): Promise<boolean> => {
    setPending(true);
    try {
      onChanged(await api.patchIssue(issue.id, changes));
      toast.success(successMessage);
      return true;
    } catch (caught) {
      toast.error(messageFor(caught));
      return false;
    } finally {
      setPending(false);
    }
  };

  const rename = async (title: string) => {
    if (await apply({ title }, title === "" ? "Issue title reset." : "Issue renamed.")) {
      setRenameOpen(false);
    }
  };

  const resolveIn = async (version: string) => {
    if (await apply({ status: "resolved", resolved_in_release: version }, `Issue resolved in ${version}.`)) {
      setResolveInOpen(false);
    }
  };

  const assign = (assigneeId: number | null) => {
    const message =
      assigneeId === null ? "Issue unassigned." : assigneeId === currentUserId ? "Issue assigned to you." : "Issue assigned.";
    void apply({ assignee_id: assigneeId }, message);
  };

  const ignore = (condition: IgnoreCondition | null) => {
    void apply(condition === null ? { status: "ignored" } : { status: "ignored", ignore_until: condition }, "Issue ignored.");
  };

  const reopenButton = (
    <Button
      variant="outline"
      size="sm"
      disabled={pending}
      onClick={() => void apply({ status: "unresolved" }, "Issue marked unresolved.")}
    >
      <CircleDot aria-hidden="true" />
      Reopen
    </Button>
  );

  return (
    <div className="flex flex-wrap items-center gap-2">
      {issue.status === "resolved" ? (
        reopenButton
      ) : (
        <SplitButton
          menuLabel="More ways to resolve"
          disabled={pending}
          menu={<DropdownMenuItem onSelect={() => setResolveInOpen(true)}>Resolve in a version…</DropdownMenuItem>}
        >
          <Button
            size="sm"
            className="rounded-r-none"
            disabled={pending}
            onClick={() => void apply({ status: "resolved" }, "Issue marked resolved.")}
          >
            <CircleCheck aria-hidden="true" />
            Resolve
          </Button>
        </SplitButton>
      )}
      <IgnoreMenu disabled={pending} onIgnore={ignore} />
      {issue.status === "ignored" && reopenButton}
      {issue.status === "resolved" && (
        <Button variant="outline" size="sm" disabled={pending} onClick={() => setResolveInOpen(true)}>
          <Tag aria-hidden="true" />
          Set fix version…
        </Button>
      )}

      <AssigneeMenu
        slug={slug}
        assignee={issue.assignee}
        currentUserId={currentUserId}
        disabled={pending}
        onAssign={assign}
      />

      <SplitButton
        menuLabel="More ways to share"
        variant="outline"
        menu={<DropdownMenuItem onSelect={() => setLinkOpen(true)}>Link without sign-in…</DropdownMenuItem>}
      >
        {/*
          `value` is a function rather than the URL string itself: this bar
          stays mounted while EventNavigator steps through events and rewrites
          the `event` query param, so reading `window.location.href` now
          (render time) would go stale the moment the user moves on. The
          function defers that read to the click itself.
        */}
        <CopyButton
          value={() => window.location.href}
          label="Issue link"
          variant="outline"
          size="sm"
          className="rounded-r-none"
        >
          Share
        </CopyButton>
      </SplitButton>

      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button type="button" variant="outline" size="icon-sm" aria-label="More actions" disabled={pending}>
            <Ellipsis aria-hidden="true" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem onSelect={() => setRenameOpen(true)}>
            <Pencil aria-hidden="true" />
            Rename
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={() => setMergeOpen(true)}>
            <GitMerge aria-hidden="true" />
            Merge into…
          </DropdownMenuItem>
          {isOwner && (
            <DropdownMenuItem onSelect={() => setDeleteOpen(true)}>
              <Trash2 aria-hidden="true" />
              Delete
            </DropdownMenuItem>
          )}
        </DropdownMenuContent>
      </DropdownMenu>

      <RenameIssueDialog
        issue={issue}
        open={renameOpen}
        pending={pending}
        onOpenChange={setRenameOpen}
        onRename={(title) => void rename(title)}
      />

      <ResolveInVersionDialog
        open={resolveInOpen}
        pending={pending}
        onOpenChange={setResolveInOpen}
        onResolve={(version) => void resolveIn(version)}
      />

      <DigestLinkDialog issueId={issue.id} open={linkOpen} onOpenChange={setLinkOpen} />

      <DeleteIssuesDialog
        deletion={deleteOpen ? { kind: "selected", ids: [issue.id] } : null}
        onClose={() => setDeleteOpen(false)}
        onDeleted={() => {
          setDeleteOpen(false);
          toast.success("Issue deleted.");
          onDeleted();
        }}
      />

      <MergeDialog
        slug={slug}
        sourceIssueId={issue.id}
        sourceTimesSeen={issue.times_seen}
        open={mergeOpen}
        onOpenChange={setMergeOpen}
        onMerged={(targetId) => {
          setMergeOpen(false);
          onMerged(targetId);
        }}
      />
    </div>
  );
}

interface SplitButtonProps {
  children: ReactNode;
  menuLabel: string;
  menu: ReactNode;
  variant?: "default" | "outline";
  disabled?: boolean;
}

function SplitButton({ children, menuLabel, menu, variant = "default", disabled = false }: SplitButtonProps) {
  return (
    <div className="flex">
      {children}
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button type="button" variant={variant} size="icon-sm" className="-ml-px rounded-l-none" aria-label={menuLabel} disabled={disabled}>
            <ChevronDown aria-hidden="true" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">{menu}</DropdownMenuContent>
      </DropdownMenu>
    </div>
  );
}
