import { History } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { toast } from "sonner";

import type { IssueChange, IssueChangesPage, IssueSummary } from "@/api";
import { api } from "@/apiClient";
import { EmptyState } from "@/components/EmptyState";
import { ErrorState } from "@/components/ErrorState";
import { RelativeTime } from "@/components/RelativeTime";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { messageFor } from "@/errors";
import { useAsyncResource } from "@/hooks/useAsyncResource";

import { DetailSection } from "./DetailSection";
import { changeSummary, changeVia } from "./issueChanges";

interface OlderChanges extends IssueChangesPage {
  readonly newest: IssueChangesPage;
}

export function IssueChangesSection({ issue }: { issue: IssueSummary }) {
  const load = useCallback(() => api.listIssueChanges(issue.id), [issue.id]);
  const { state, reload } = useAsyncResource(load);
  const [older, setOlder] = useState<OlderChanges | null>(null);
  const [loadingOlder, setLoadingOlder] = useState(false);

  const listedFor = useRef(issue);
  useEffect(() => {
    if (listedFor.current !== issue) {
      listedFor.current = issue;
      void reload({ silent: true });
    }
  }, [issue, reload]);

  const newest = state.status === "ready" ? state.value : null;
  const appended = older !== null && older.newest === newest ? older : null;
  const changes = [...(newest?.changes ?? []), ...(appended?.changes ?? [])];
  const nextBefore = (appended ?? newest)?.next_before ?? null;

  const showOlder = async (page: IssueChangesPage, before: number) => {
    setLoadingOlder(true);
    try {
      const next = await api.listIssueChanges(issue.id, before);
      setOlder({ newest: page, changes: [...(appended?.changes ?? []), ...next.changes], next_before: next.next_before });
    } catch (caught) {
      toast.error(messageFor(caught));
    } finally {
      setLoadingOlder(false);
    }
  };

  return (
    <DetailSection title="History" description="What people and AI assistants changed on this issue.">
      {state.status === "loading" && <Skeleton className="h-24 w-full" />}

      {state.status === "failed" && <ErrorState className="py-8" message={state.message} onRetry={reload} />}

      {newest !== null && changes.length === 0 && (
        <EmptyState
          className="py-8"
          icon={History}
          title="No changes"
          description="Changes of status, title and assignee, and merges, appear here."
        />
      )}

      {changes.length > 0 && (
        <ul className="divide-border divide-y">
          {changes.map((change) => (
            <ChangeRow key={change.id} change={change} issueId={issue.id} />
          ))}
        </ul>
      )}

      {newest !== null && nextBefore !== null && (
        <Button
          variant="outline"
          size="sm"
          className="mt-3"
          disabled={loadingOlder}
          onClick={() => void showOlder(newest, nextBefore)}
        >
          Show older
        </Button>
      )}
    </DetailSection>
  );
}

function ChangeRow({ change, issueId }: { change: IssueChange; issueId: number }) {
  const via = changeVia(change);
  return (
    <li className="space-y-1 py-2 first:pt-0 last:pb-0">
      <p className="text-sm break-words">{changeSummary(change)}</p>
      <p className="text-muted-foreground flex flex-wrap items-center gap-x-1.5 text-xs">
        <span className="break-all">{change.author?.name ?? "Removed account"}</span>
        {change.author?.kind === "agent" && <Badge variant="secondary">Agent</Badge>}
        {via !== null && <span>{via}</span>}
        {change.issue_id !== issueId && <span>on merged issue #{change.issue_id}</span>}
        <span aria-hidden="true">·</span>
        <RelativeTime iso={change.created_at} />
      </p>
    </li>
  );
}
