import { Link2, Ticket } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router-dom";

import type { TrackerLink } from "@/api";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { useSession } from "@/features/auth/SessionProvider";

import { AttachTaskDialog } from "./AttachTaskDialog";
import { CreateTaskControl } from "./CreateTaskControl";
import { trackersWithoutTask } from "./taskLinks";
import { LinkedTask } from "./LinkedTask";
import { UnlinkTaskDialog } from "./UnlinkTaskDialog";
import { UnsettledTaskDialog } from "./UnsettledTaskDialog";
import { useIssueTasks } from "./useIssueTasks";

interface IssueTasksProps {
  issueId: number;
  slug: string;
}

export function IssueTasks({ issueId, slug }: IssueTasksProps) {
  const { session } = useSession();
  const isOwner = session.state === "authenticated" && session.user.role === "owner";
  const { state, reload, creatingIn, unsettled, setUnsettled, create, attach, unlink } = useIssueTasks(issueId);
  const [attachOpen, setAttachOpen] = useState(false);
  const [unlinking, setUnlinking] = useState<TrackerLink | null>(null);

  if (state.status === "loading") {
    return <Skeleton className="h-8 w-40" />;
  }
  if (state.status === "failed") {
    return (
      <p role="alert" className="text-muted-foreground text-xs">
        Could not load the issue&apos;s tasks: {state.message}{" "}
        <Button type="button" variant="link" size="sm" className="h-auto p-0 text-xs" onClick={() => void reload()}>
          Retry
        </Button>
      </p>
    );
  }

  const { links, integrations } = state.value;
  const trackers = trackersWithoutTask(state.value);

  return (
    <div role="group" aria-label="Tasks" className="flex flex-wrap items-center gap-2">
      {links.map((link) => (
        <LinkedTask
          key={link.id}
          link={link}
          onUnlink={setUnlinking}
          onSettle={(interrupted) => setUnsettled({ kind: "interrupted", link: interrupted })}
        />
      ))}

      <CreateTaskControl trackers={trackers} creatingIn={creatingIn} onCreate={(tracker) => void create(tracker)} />

      {isOwner && links.length === 0 && integrations.length === 0 && (
        <Button asChild variant="ghost" size="sm" className="text-muted-foreground">
          <Link to={`/${slug}/settings/trackers`}>
            <Ticket aria-hidden="true" />
            Set up an issue tracker
          </Link>
        </Button>
      )}

      <Button type="button" variant="ghost" size="sm" className="text-muted-foreground" onClick={() => setAttachOpen(true)}>
        <Link2 aria-hidden="true" />
        Attach task
      </Button>

      <AttachTaskDialog open={attachOpen} trackers={trackers} onOpenChange={setAttachOpen} onAttach={attach} />
      <UnlinkTaskDialog target={unlinking} onClose={() => setUnlinking(null)} onUnlink={unlink} />
      <UnsettledTaskDialog
        task={unsettled}
        integrations={integrations}
        onClose={() => setUnsettled(null)}
        onCreate={create}
        onAttach={attach}
        onRemove={unlink}
      />
    </div>
  );
}
