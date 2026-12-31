import { useCallback, useEffect, useState } from "react";
import { useNavigate, useParams, useSearchParams } from "react-router-dom";

import { isMergedIssue, type EventSummary } from "@/api";
import { NotFoundPage } from "@/app/NotFoundPage";
import { ErrorState } from "@/components/ErrorState";
import { Skeleton } from "@/components/ui/skeleton";
import { api } from "@/apiClient";
import { issueViews } from "@/features/issues/issueViews";
import type { TimeRangeValue } from "@/features/issues/TimeRangePicker";
import { useProjects } from "@/features/projects/ProjectsProvider";
import { issueTitle } from "@/lib/issueLabels";

import { EventFilterBar } from "./EventFilterBar";
import { EventNavigator } from "./EventNavigator";
import { EventPanels } from "./EventPanels";
import { eventScopeFromParams, paramsWithEnvironment } from "./eventScope";
import { paramsWithTimeRange, resolveTimeRange, sharedIssueUrl, timeRangeFromParams } from "./eventWindow";
import { GroupingInfoPanel } from "./GroupingInfoPanel";
import { IssueActions } from "./IssueActions";
import { IssueChangesSection } from "./IssueChangesSection";
import { IssueHeader } from "./IssueHeader";
import { IssueStatsChart } from "./IssueStatsChart";
import { IssueTasks } from "./IssueTasks";
import { issueIdFromParam } from "./issueIdParam";
import { MergedIssueNotice } from "./MergedIssueNotice";
import { NotAnIssue } from "./NotAnIssue";
import { paramsWithSelectedEvent, selectedEventFromParams } from "./selectedEvent";
import { TagFacets } from "./TagFacets";
import { UserFeedbackSection } from "./UserFeedbackSection";
import { UsersFacet } from "./UsersFacet";
import { useAsyncResource } from "@/hooks/useAsyncResource";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";

export function IssueDetailPage() {
  const { slug, issueId } = useParams<{ slug: string; issueId: string }>();
  const numericId = issueIdFromParam(issueId);

  if (slug === undefined || numericId === null) {
    return <NotAnIssue slug={slug} issueId={issueId} />;
  }

  // Keyed so that moving between issues remounts every resource, walk and
  // selection below rather than briefly showing one issue's data under
  // another's header.
  return <IssueDetail key={numericId} slug={slug} issueId={numericId} />;
}

interface IssueDetailProps {
  slug: string;
  issueId: number;
}

function IssueDetail({ slug, issueId }: IssueDetailProps) {
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const initialEventId = selectedEventFromParams(searchParams);
  const [selectedEvent, setSelectedEvent] = useState<EventSummary | null | undefined>(undefined);
  // Seeded from the URL so a notification's link opens under the environment
  // it was sent for, and written back so a reload keeps the reader's choice.
  const [environment, setEnvironment] = useState(() => eventScopeFromParams(searchParams).environment);
  // What the picker displays — a relative choice stays relative here, so its
  // label keeps reading "Last 24 hours" rather than the dates it resolves to.
  const [timeRange, setTimeRange] = useState<TimeRangeValue>(() => timeRangeFromParams(searchParams));
  // What the pager actually queries: `timeRange` frozen into absolute bounds
  // at the moment it was picked. See eventWindow.ts's resolveTimeRange for
  // why the pager must not re-resolve a relative period on its own.
  const [eventWindow, setEventWindow] = useState<TimeRangeValue>(() => resolveTimeRange(timeRange, new Date()));

  const handleEnvironmentChange = useCallback(
    (next: string) => {
      setEnvironment(next);
      setSearchParams((current) => paramsWithSelectedEvent(paramsWithEnvironment(current, next), null), { replace: true });
    },
    [setSearchParams]
  );

  const handleTimeRangeChange = useCallback(
    (next: TimeRangeValue) => {
      setTimeRange(next);
      setEventWindow(resolveTimeRange(next, new Date()));
      setSearchParams((current) => paramsWithSelectedEvent(paramsWithTimeRange(current, next), null), { replace: true });
    },
    [setSearchParams]
  );

  const { state: projects } = useProjects();
  const sourceLinks =
    projects.status === "ready" ? (projects.projects.find((candidate) => candidate.slug === slug) ?? null) : null;

  const loadIssue = useCallback(() => api.getIssue(issueId), [issueId]);
  const issue = useAsyncResource(loadIssue);
  const loadedIssue =
    issue.state.status === "ready" && !isMergedIssue(issue.state.value) ? issue.state.value.issue : null;
  useDocumentTitle(loadedIssue === null ? null : issueTitle(loadedIssue));
  const viewedIssueId = loadedIssue?.id ?? null;
  useEffect(() => {
    if (viewedIssueId !== null) {
      issueViews.record(viewedIssueId);
    }
  }, [viewedIssueId]);

  if (issue.state.status === "loading") {
    return <IssueDetailSkeleton />;
  }

  if (issue.state.status === "failed") {
    // A 404 here means this issue's project is outside the caller's scope —
    // retrying will 404 forever, so this renders the not-found route rather
    // than ErrorState's Retry.
    if (issue.state.notFound) {
      return <NotFoundPage />;
    }
    return <ErrorState message={issue.state.message} onRetry={issue.reload} />;
  }

  const result = issue.state.value;
  if (isMergedIssue(result)) {
    return <MergedIssueNotice slug={slug} mergedIntoId={result.merged_into_id} />;
  }

  return (
    <>
      <IssueHeader
        issue={result.issue}
        slug={slug}
        latestMessage={selectedEvent?.message ?? null}
        regression={result.regression}
        actions={
          <div className="space-y-2">
            <IssueActions
              issue={result.issue}
              slug={slug}
              selectedEventId={selectedEvent?.event_id ?? null}
              shareUrl={() => sharedIssueUrl(window.location.href, selectedEvent?.event_id ?? null, eventWindow)}
              onChanged={issue.replace}
              onMerged={(targetId) => navigate(`/${slug}/issues/${targetId}`, { replace: true })}
              onDeleted={() => navigate(`/${slug}/issues`, { replace: true })}
            />
            <IssueTasks issueId={issueId} slug={slug} />
          </div>
        }
      />

      <div className="grid min-w-0 gap-4 p-4 sm:p-6 xl:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
        <div className="min-w-0 space-y-4">
          <EventFilterBar
            environments={result.environments}
            environment={environment}
            onEnvironmentChange={handleEnvironmentChange}
            timeRange={timeRange}
            onTimeRangeChange={handleTimeRangeChange}
          />
          <EventNavigator
            issueId={issueId}
            initialEventId={initialEventId}
            onSelect={setSelectedEvent}
            environment={environment}
            timeRange={eventWindow}
          />
          <EventPanels selectedEvent={selectedEvent} sourceLinks={sourceLinks} />
        </div>

        <div className="min-w-0 space-y-4">
          <IssueStatsChart slug={slug} issueId={issueId} />
          <IssueChangesSection issue={result.issue} />
          <UserFeedbackSection issueId={issueId} />
          {result.issue.users_seen > 0 && <UsersFacet issueId={issueId} />}
          <TagFacets slug={slug} detail={result} />
          <GroupingInfoPanel fingerprint={result.issue.fingerprint} />
        </div>
      </div>
    </>
  );
}

function IssueDetailSkeleton() {
  return (
    <div className="space-y-4 p-4 sm:p-6">
      <Skeleton className="h-6 w-2/3" />
      <Skeleton className="h-4 w-1/3" />
      <Skeleton className="h-9 w-80" />
      <Skeleton className="h-48 w-full" />
    </div>
  );
}
