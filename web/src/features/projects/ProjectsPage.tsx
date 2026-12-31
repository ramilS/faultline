import { CreateProjectDialog } from "@/features/projects/CreateProjectDialog";
import { ProjectIdentity } from "@/features/projects/ProjectIdentity";
import { FolderPlus, Plus } from "lucide-react";
import { useCallback, useState } from "react";
import { Link } from "react-router-dom";

import type { ProjectIssueCounts } from "@/api";
import { api } from "@/apiClient";
import { BrandIcon } from "@/components/BrandIcon";
import { EmptyState } from "@/components/EmptyState";
import { ErrorState } from "@/components/ErrorState";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { useSession } from "@/features/auth/SessionProvider";
import { useProjects } from "@/features/projects/ProjectsProvider";
import { platformLabel } from "@/features/projects/platforms";
import { projectsEmptyState } from "@/features/projects/projectsEmptyState";
import { PageHeader } from "@/components/PageHeader";
import { useAsyncResource } from "@/hooks/useAsyncResource";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";

export function ProjectsPage() {
  const { session } = useSession();
  const isOwner = session.state === "authenticated" && session.user.role === "owner";
  const { state, reload } = useProjects();
  const emptyState = projectsEmptyState(isOwner ? "owner" : "member");
  const counts = useAsyncResource<ProjectIssueCounts[]>(useCallback(() => api.listIssueCounts(), []));
  const [creating, setCreating] = useState(false);
  useDocumentTitle("Projects");
  const newProjectButton = (
    <Button size="sm" onClick={() => setCreating(true)}>
      <Plus className="size-4" aria-hidden="true" />
      New project
    </Button>
  );

  return (
    <>
      <PageHeader title="Projects">
        {isOwner && state.status === "ready" && state.projects.length > 0 && newProjectButton}
      </PageHeader>

      <div className="p-4 sm:p-6">
        {state.status === "loading" && (
          <div className="space-y-2">
            {[0, 1, 2].map((row) => (
              <Skeleton key={row} className="h-16 w-full" />
            ))}
          </div>
        )}

        {state.status === "failed" && <ErrorState message={state.message} onRetry={() => void reload()} />}

        {state.status === "ready" && state.projects.length === 0 && (
          <EmptyState
            icon={FolderPlus}
            title={emptyState.title}
            description={emptyState.description}
            action={emptyState.canCreate ? newProjectButton : undefined}
          />
        )}

        {state.status === "ready" && state.projects.length > 0 && counts.state.status === "failed" && (
          <ErrorState title="Issue counts are missing" message={counts.state.message} onRetry={() => void counts.reload()} />
        )}

        {state.status === "ready" && state.projects.length > 0 && (
          <ul className="grid gap-2 sm:grid-cols-2 xl:grid-cols-3">
            {state.projects.map((project) => (
              <li key={project.id}>
                <Link
                  to={`/${project.slug}/issues`}
                  className="hover:border-foreground/20 hover:bg-accent/40 block rounded-lg border p-4 transition-colors"
                >
                  <span className="flex items-center gap-2"><ProjectIdentity project={project} /><span className="truncate font-medium">{project.name}</span></span>
                  <span className="text-muted-foreground mt-0.5 block truncate font-mono text-xs">
                    {project.slug}
                  </span>
                  {counts.state.status === "loading" && <Skeleton className="mt-3 h-5 w-40" />}
                  {counts.state.status === "ready" && (
                    <IssueCounts counts={counts.state.value.find((entry) => entry.project_slug === project.slug)} />
                  )}
                  <span className="text-muted-foreground mt-3 flex items-center gap-1.5 text-xs">
                    <BrandIcon category="platform" value={project.platform} className="size-3.5" />
                    {platformLabel(project.platform)}
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        )}
      </div>

      {isOwner && <CreateProjectDialog open={creating} onOpenChange={setCreating} />}
    </>
  );
}

function IssueCounts({ counts }: { counts: ProjectIssueCounts | undefined }) {
  if (counts === undefined) {
    return <span className="text-muted-foreground mt-3 block text-sm">No unresolved issues in 14 days</span>;
  }
  return (
    <span className="mt-3 block text-sm">
      {counts.unresolved_14d} unresolved in 14 days
      {counts.new_24h > 0 && <span className="text-level-error">, {counts.new_24h} new in 24 hours</span>}
    </span>
  );
}
