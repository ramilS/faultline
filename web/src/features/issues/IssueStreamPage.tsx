import { ArrowUp, Bug, RefreshCw, SearchX } from "lucide-react";
import { useMemo, useState } from "react";
import { Link, Navigate, useLocation, useParams } from "react-router-dom";
import { toast } from "sonner";

import { NotFoundPage } from "@/app/NotFoundPage";
import { EmptyState } from "@/components/EmptyState";
import { ErrorState } from "@/components/ErrorState";
import { PageHeader } from "@/components/PageHeader";
import { Button } from "@/components/ui/button";
import { useSession } from "@/features/auth/SessionProvider";
import { BulkActionBar } from "@/features/issues/BulkActionBar";
import { DeleteIssuesDialog } from "@/features/issues/DeleteIssuesDialog";
import { IssueFilterBar } from "@/features/issues/IssueFilterBar";
import { IssueTable, IssueTableSkeleton } from "@/features/issues/IssueTable";
import { SavedFiltersMenu } from "@/features/issues/SavedFiltersMenu";
import { useAutoRefresh, useAutoRefreshPreference } from "@/features/issues/useAutoRefresh";
import { useBulkTriage } from "@/features/issues/useBulkTriage";
import { useIssueStream } from "@/features/issues/useIssueStream";
import { useUrlFilters } from "@/features/issues/useUrlFilters";
import { projectsEmptyState } from "@/features/projects/projectsEmptyState";
import { useProjects } from "@/features/projects/ProjectsProvider";
import type { IssueDeletion } from "@/features/issues/issueDeletion";
import { hasFiltersToClear, isFilteredEmptyState, issueRequestFrom, streamKey, windowColumnLabel } from "@/lib/issueFilters";
import { hasMore } from "@/lib/issueStream";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";

export function IssueStreamPage() {
  const { slug } = useParams<{ slug: string }>();

  if (slug === undefined) {
    return <ErrorState title="No project selected" message="This URL is missing a project slug." />;
  }

  return <IssueStreamView slug={slug} />;
}

/** Every project the caller can read, in one stream. */
export function AllIssuesPage() {
  const { state } = useProjects();
  const { search } = useLocation();
  if (state.status === "ready" && state.projects.length === 1) {
    return <Navigate to={{ pathname: `/${state.projects[0].slug}/issues`, search }} replace />;
  }
  return <IssueStreamView slug={null} />;
}

/** `slug` null is the every-project stream; otherwise one project's. */
function IssueStreamView({ slug }: { slug: string | null }) {
  const controls = useUrlFilters();
  const { filters } = controls;
  const { state: projects } = useProjects();
  const projectNames = useMemo(
    () =>
      new Map(projects.status === "ready" ? projects.projects.map((project) => [project.slug, project.name]) : []),
    [projects]
  );
  useDocumentTitle(slug === null ? "All issues" : `Issues · ${projectNames.get(slug) ?? slug}`);
  const { phase, stream, loadingMore, loadMoreError, loadMore, reload, applyUpdates, refresh, newCount, refreshError } =
    useIssueStream(slug, filters);
  const autoRefresh = useAutoRefreshPreference();
  useAutoRefresh(autoRefresh.enabled, refresh);
  const triage = useBulkTriage(streamKey(slug, filters), applyUpdates);
  const { session } = useSession();
  const isOwner = session.state === "authenticated" && session.user.role === "owner";
  const [deletion, setDeletion] = useState<IssueDeletion | null>(null);

  // A 404 here means this project is outside the caller's scope — the whole
  // screen is the wrong chrome for that, not just this one slot, so it
  // preempts the header and filter bar rather than nesting inside them.
  if (phase.kind === "failed" && phase.notFound) {
    return <NotFoundPage />;
  }

  const issues = stream.issues;

  return (
    <>
      <PageHeader
        className="flex-wrap"
        title={slug === null ? "All issues" : "Issues"}
      >
        {newCount > 0 && (
          <Button size="sm" onClick={reload}>
            <ArrowUp aria-hidden="true" />
            {newCount} new
          </Button>
        )}
        <SavedFiltersMenu key={slug} slug={slug} filters={filters} />
        {autoRefresh.enabled && refreshError !== null && (
          <span role="status" className="text-level-error text-xs" title={refreshError}>
            Refresh failed
          </span>
        )}
        <Button
          variant="ghost"
          size="sm"
          aria-pressed={autoRefresh.enabled}
          title={autoRefresh.enabled ? "Updates the list every 30 seconds while this tab is open" : "Auto-refresh is off"}
          onClick={() => autoRefresh.setEnabled(!autoRefresh.enabled)}
        >
          <RefreshCw aria-hidden="true" className={autoRefresh.enabled ? undefined : "opacity-50"} />
          <span className="max-sm:sr-only">Auto-refresh {autoRefresh.enabled ? "on" : "off"}</span>
        </Button>
      </PageHeader>

      <IssueFilterBar slug={slug} controls={controls} />

      {phase.kind === "loading" && <IssueTableSkeleton />}

      {phase.kind === "failed" && <ErrorState message={phase.message} onRetry={reload} />}

      {phase.kind === "ready" && issues.length === 0 && (
        <StreamEmptyState
          slug={slug}
          isOwner={isOwner}
          hasNoProjects={projects.status === "ready" && projects.projects.length === 0}
          filtered={isFilteredEmptyState(filters)}
          canClearFilters={hasFiltersToClear(filters)}
          onClearFilters={controls.clear}
        />
      )}

      {phase.kind === "ready" && issues.length > 0 && (
        <>
          <IssueTable
            issues={issues}
            projectNames={slug === null ? projectNames : null}
            selectedIds={triage.selectedIds}
            showStatus={filters.statuses.length !== 1}
            windowLabel={windowColumnLabel(filters)}
            sort={filters.sort}
            onSortChange={controls.setSort}
            onSelectedChange={triage.setSelected}
            onSelectAllChange={(selected) =>
              triage.setAllSelected(
                issues.map((issue) => issue.id),
                selected
              )
            }
          />

          <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-4 sm:px-6">
            <p className="text-muted-foreground text-xs">
              {issues.length} {issues.length === 1 ? "issue" : "issues"}
              {hasMore(stream) && " loaded so far"}
            </p>

            {hasMore(stream) && (
              <Button variant="outline" size="sm" onClick={loadMore} disabled={loadingMore}>
                {loadingMore ? "Loading…" : "Load more"}
              </Button>
            )}
          </div>

          {loadMoreError !== null && (
            <p role="alert" className="text-level-error px-4 pb-4 sm:px-6 text-sm">
              {loadMoreError}
            </p>
          )}
        </>
      )}

      <BulkActionBar
        selectedCount={triage.selectedIds.size}
        busy={triage.busy}
        error={triage.error}
        onResolve={() => triage.apply("resolved")}
        onIgnore={(condition) => triage.apply("ignored", condition)}
        onClear={triage.clear}
        onDelete={isOwner ? () => setDeletion({ kind: "selected", ids: [...triage.selectedIds] }) : undefined}
      />

      <DeleteIssuesDialog
        deletion={deletion}
        alternative={
          slug === null
            ? null
            : {
                deletion: { kind: "matching", slug, filters: issueRequestFrom(filters, 1) },
                label: "Delete every issue in this project that matches the current filters, not only the selected ones"
              }
        }
        onClose={() => setDeletion(null)}
        onDeleted={(deleted) => {
          setDeletion(null);
          triage.clear();
          reload();
          toast.success(`${deleted} ${deleted === 1 ? "issue" : "issues"} deleted.`);
        }}
      />
    </>
  );
}

interface StreamEmptyStateProps {
  slug: string | null;
  isOwner: boolean;
  hasNoProjects: boolean;
  filtered: boolean;
  canClearFilters: boolean;
  onClearFilters: () => void;
}

function StreamEmptyState({ slug, isOwner, hasNoProjects, filtered, canClearFilters, onClearFilters }: StreamEmptyStateProps) {
  if (filtered) {
    return (
      <EmptyState
        icon={SearchX}
        title="No issues match these filters"
        description={
          slug === null
            ? "Nothing in your projects matches the current filters together."
            : "Nothing in this project matches the current filters together."
        }
        action={
          canClearFilters ? (
            <Button variant="outline" size="sm" onClick={onClearFilters}>
              Clear filters
            </Button>
          ) : undefined
        }
      />
    );
  }

  if (slug === null) {
    if (hasNoProjects) {
      const { title, description } = projectsEmptyState(isOwner ? "owner" : "member");
      return (
        <EmptyState
          icon={Bug}
          title={title}
          description={description}
          action={
            isOwner ? (
              <Button asChild size="sm">
                <Link to="/projects">View projects</Link>
              </Button>
            ) : undefined
          }
        />
      );
    }
    return (
      <EmptyState
        icon={Bug}
        title="No issues yet"
        description="Issues appear here as soon as any of your projects receives its first event."
        action={
          <Button asChild variant="outline" size="sm">
            <Link to="/projects">View projects</Link>
          </Button>
        }
      />
    );
  }

  return (
    <EmptyState
      icon={Bug}
      title="No issues yet"
      description="Issues appear here as soon as an SDK configured with this project's DSN reports its first event."
      action={
        <div className="flex flex-wrap justify-center gap-2">
          <Button asChild size="sm">
            <Link to={`/${slug}/settings/keys`}>Set up the SDK</Link>
          </Button>
          <Button asChild variant="outline" size="sm">
            <Link to={`/${slug}/settings/filters`}>Check filters and limits</Link>
          </Button>
        </div>
      }
    />
  );
}
