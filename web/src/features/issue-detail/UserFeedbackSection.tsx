import { useCallback } from "react";

import type { UserFeedback } from "@/api";
import { api } from "@/apiClient";
import { ErrorState } from "@/components/ErrorState";
import { RelativeTime } from "@/components/RelativeTime";
import { useAsyncResource } from "@/hooks/useAsyncResource";

import { DetailSection } from "./DetailSection";
import { feedbackAuthor, feedbackCountLabel } from "./userFeedback";

interface UserFeedbackSectionProps {
  issueId: number;
}

export function UserFeedbackSection({ issueId }: UserFeedbackSectionProps) {
  const load = useCallback(() => api.listIssueFeedback(issueId), [issueId]);
  const { state, reload } = useAsyncResource(load);

  if (state.status === "loading" || (state.status === "ready" && state.value.total === 0)) {
    return null;
  }

  return (
    <DetailSection title="User feedback">
      {state.status === "failed" && <ErrorState className="py-8" message={state.message} onRetry={reload} />}

      {state.status === "ready" && (
        <>
          <p className="text-muted-foreground mb-2 text-xs tabular-nums">
            {feedbackCountLabel(state.value.total, state.value.feedback.length)}
          </p>
          <ul className="divide-border divide-y">
            {state.value.feedback.map((item) => (
              <FeedbackRow key={item.id} item={item} />
            ))}
          </ul>
        </>
      )}
    </DetailSection>
  );
}

function FeedbackRow({ item }: { item: UserFeedback }) {
  return (
    <li className="space-y-1 py-2 first:pt-0 last:pb-0">
      <p className="text-sm break-words whitespace-pre-wrap">{item.message}</p>
      {/* Text, not links: the email and URL are whatever the end user or SDK
          sent, so they must never become mailto: or navigable links. */}
      <p className="text-muted-foreground flex flex-wrap gap-x-3 text-xs break-all">
        <span>{feedbackAuthor(item)}</span>
        <RelativeTime iso={item.received_at} />
        {item.environment !== null && <span>{item.environment}</span>}
      </p>
      {item.url !== null && <p className="text-muted-foreground font-mono text-[11px] break-all">{item.url}</p>}
    </li>
  );
}
