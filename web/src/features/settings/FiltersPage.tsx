import { useCallback } from "react";
import { Link, Navigate, useParams } from "react-router-dom";

import type { InboundFilters, Project } from "@/api";
import { NotFoundPage } from "@/app/NotFoundPage";
import { api } from "@/apiClient";
import { ErrorState } from "@/components/ErrorState";
import { PageHeader } from "@/components/PageHeader";
import { Skeleton } from "@/components/ui/skeleton";
import { useSession } from "@/features/auth/SessionProvider";
import { useProjects } from "@/features/projects/ProjectsProvider";
import { useProjectName } from "@/features/projects/useProjectName";
import { AllowedDomainsForm } from "@/features/settings/AllowedDomainsForm";
import { InboundFiltersCard } from "@/features/settings/InboundFiltersCard";
import { ProjectRateLimitForm } from "@/features/settings/ProjectRateLimitForm";
import { SpikeProtectionForm } from "@/features/settings/SpikeProtectionForm";
import { useAsyncResource } from "@/hooks/useAsyncResource";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";
import { useScrollToHash } from "@/hooks/useScrollToHash";

export function FiltersPage() {
  const { slug } = useParams<{ slug: string }>();
  return slug === undefined ? <Navigate to="/projects" replace /> : <FiltersScreen slug={slug} />;
}

function FiltersScreen({ slug }: { slug: string }) {
  useDocumentTitle(`Filters & limits · ${useProjectName(slug)}`);
  const { session } = useSession();
  const isOwner = session.state === "authenticated" && session.user.role === "owner";
  const { state, reload, storeProject } = useProjects();
  const project = state.status === "ready" ? state.projects.find((candidate) => candidate.slug === slug) : undefined;

  if (state.status === "ready" && project === undefined) {
    return <NotFoundPage />;
  }

  return (
    <>
      <PageHeader
        title="Filters & limits"
        description={
          isOwner ? (
            <>
              Dropped events are not stored. To keep them without being notified, use{" "}
              <Link to={`/${slug}/settings/notifications`} className="underline underline-offset-4">
                mute rules
              </Link>
              .
            </>
          ) : (
            "Dropped events are not stored. An owner changes these limits and sets up inbound filters and spike protection."
          )
        }
      />
      <div className="max-w-3xl space-y-4 p-4 sm:p-6">
        {state.status === "loading" && <Skeleton className="h-48 w-full" />}
        {state.status === "failed" && <ErrorState message={state.message} onRetry={() => void reload()} />}
        {project !== undefined &&
          (isOwner ? (
            <OwnerFilters key={project.id} project={project} onProjectSaved={storeProject} />
          ) : (
            <AcceptanceLimits key={project.id} project={project} editable={false} onSaved={storeProject} />
          ))}
      </div>
    </>
  );
}

function OwnerFilters({ project, onProjectSaved }: { project: Project; onProjectSaved: (project: Project) => void }) {
  const { slug } = project;
  const inbound = useAsyncResource<InboundFilters>(useCallback(() => api.getInboundFilters(slug), [slug]));
  useScrollToHash(inbound.state.status !== "loading");

  return (
    <>
      <InboundFiltersCard slug={slug} filters={inbound} />
      <AcceptanceLimits project={project} editable onSaved={onProjectSaved} />
      <SpikeProtectionForm slug={slug} />
    </>
  );
}

interface AcceptanceLimitsProps {
  project: Project;
  editable: boolean;
  onSaved: (project: Project) => void;
}

function AcceptanceLimits(props: AcceptanceLimitsProps) {
  return (
    <>
      <AllowedDomainsForm {...props} />
      <ProjectRateLimitForm {...props} />
    </>
  );
}
