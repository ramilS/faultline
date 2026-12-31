import { Plus, Ticket } from "lucide-react";
import { useCallback, useState } from "react";
import { Navigate, useParams } from "react-router-dom";

import type { TrackerIntegration } from "@/api";
import { NotFoundPage } from "@/app/NotFoundPage";
import { api } from "@/apiClient";
import { EmptyState } from "@/components/EmptyState";
import { ErrorState } from "@/components/ErrorState";
import { PageHeader } from "@/components/PageHeader";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { useProjectName } from "@/features/projects/useProjectName";
import { AllProjectsSection } from "@/features/settings/AllProjectsSection";
import { DeleteTrackerDialog } from "@/features/settings/DeleteTrackerDialog";
import { servesProject } from "@/features/settings/notificationChannelFormModel";
import { TrackerDialog } from "@/features/settings/TrackerDialog";
import { SharedTrackerList, TrackerList } from "@/features/settings/TrackerList";
import { TrackerPreviewDialog } from "@/features/settings/TrackerPreviewDialog";
import { useAsyncResource } from "@/hooks/useAsyncResource";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";

const ALL_PROJECTS_TITLE = "Issue trackers for all projects";

interface Trackers {
  readonly own: readonly TrackerIntegration[];
  readonly shared: readonly TrackerIntegration[];
}

async function loadTrackers(slug: string | null): Promise<Trackers> {
  if (slug === null) {
    return { own: await api.listTrackerIntegrations(null), shared: [] };
  }
  const [own, instance] = await Promise.all([api.listTrackerIntegrations(slug), api.listTrackerIntegrations(null)]);
  return { own, shared: instance.filter((integration) => servesProject(integration, slug)) };
}

export function TrackersPage() {
  const { slug } = useParams<{ slug: string }>();
  return slug === undefined ? <Navigate to="/projects" replace /> : <ProjectTrackersScreen slug={slug} />;
}

function ProjectTrackersScreen({ slug }: { slug: string }) {
  useDocumentTitle(`Issue trackers · ${useProjectName(slug)}`);
  return <TrackersScreen slug={slug} />;
}

export function InstanceTrackersPage() {
  useDocumentTitle("Issue trackers · all projects");
  return <TrackersScreen slug={null} />;
}

type OpenForm = { readonly integration: TrackerIntegration | null };

function TrackersScreen({ slug }: { slug: string | null }) {
  const { state, reload } = useAsyncResource<Trackers>(useCallback(() => loadTrackers(slug), [slug]));
  const [form, setForm] = useState<OpenForm | null>(null);
  const [deleting, setDeleting] = useState<TrackerIntegration | null>(null);
  const [previewing, setPreviewing] = useState<TrackerIntegration | null>(null);

  const saveAndClose = async () => {
    setForm(null);
    await reload({ silent: true });
  };

  if (state.status === "failed" && state.notFound) {
    return <NotFoundPage />;
  }

  const trackers = state.status === "ready" ? state.value : null;
  const hasOwn = trackers !== null && trackers.own.length > 0;
  const hasShared = trackers !== null && trackers.shared.length > 0;
  const isEmpty = trackers !== null && !hasOwn && !hasShared;
  const newTrackerButton = (
    <Button size="sm" onClick={() => setForm({ integration: null })}>
      <Plus aria-hidden="true" />
      New tracker
    </Button>
  );

  return (
    <>
      <PageHeader
        title={slug === null ? ALL_PROJECTS_TITLE : "Issue trackers"}
        description={
          slug === null
            ? "Trackers that serve every project, or the ones you choose. Use them for a board several projects share."
            : "Create a task in Linear, GitHub, GitLab, Jira, YouTrack or your own tracker from an issue's page."
        }
      >
        {(hasOwn || hasShared) && newTrackerButton}
      </PageHeader>

      <div className="space-y-4 p-4 sm:p-6">
        {state.status === "loading" && (
          <div className="space-y-2">
            {[0, 1].map((row) => (
              <Skeleton key={row} className="h-14 w-full" />
            ))}
          </div>
        )}

        {state.status === "failed" && <ErrorState message={state.message} onRetry={() => void reload()} />}

        {isEmpty && (
          <EmptyState
            icon={Ticket}
            title="No issue trackers yet"
            description={
              slug === null
                ? "Add a tracker here to offer it on the issues of several projects."
                : "Add a tracker, and this project's issues get a button that creates a task with the error, its stack trace and a link back."
            }
            action={newTrackerButton}
          />
        )}

        {hasOwn && (
          <TrackerList
            integrations={trackers.own}
            onPreview={setPreviewing}
            onEdit={(integration) => setForm({ integration })}
            onDelete={setDeleting}
          />
        )}

        {hasShared && (
          <AllProjectsSection to="/settings/trackers" page={ALL_PROJECTS_TITLE}>
            <SharedTrackerList integrations={trackers.shared} />
          </AllProjectsSection>
        )}
      </div>

      <TrackerDialog slug={slug} open={form !== null} integration={form?.integration ?? null} onClose={() => setForm(null)} onSaved={saveAndClose} />
      <TrackerPreviewDialog slug={slug} integration={previewing} onClose={() => setPreviewing(null)} />
      <DeleteTrackerDialog slug={slug} target={deleting} onClose={() => setDeleting(null)} onDeleted={reload} />
    </>
  );
}
