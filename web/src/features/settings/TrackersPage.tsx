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
import { DeleteTrackerDialog } from "@/features/settings/DeleteTrackerDialog";
import { TrackerDialog } from "@/features/settings/TrackerDialog";
import { TrackerList } from "@/features/settings/TrackerList";
import { TrackerPreviewDialog } from "@/features/settings/TrackerPreviewDialog";
import { useAsyncResource } from "@/hooks/useAsyncResource";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";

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
  const { state, reload } = useAsyncResource<TrackerIntegration[]>(useCallback(() => api.listTrackerIntegrations(slug), [slug]));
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

  return (
    <>
      <PageHeader
        title={slug === null ? "Issue trackers for all projects" : "Issue trackers"}
        description={
          slug === null
            ? "Trackers that serve every project, or the ones you choose. Use them for a board several projects share."
            : "Create a task in Linear, GitHub, GitLab, Jira, YouTrack or your own tracker from an issue's page."
        }
      >
        <Button size="sm" onClick={() => setForm({ integration: null })}>
          <Plus aria-hidden="true" />
          New tracker
        </Button>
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

        {state.status === "ready" && state.value.length === 0 && (
          <EmptyState
            icon={Ticket}
            title="No issue trackers yet"
            description={
              slug === null
                ? "Add a tracker here to offer it on the issues of several projects."
                : "Add a tracker, and this project's issues get a button that creates a task with the error, its stack trace and a link back. Trackers for all projects are set up separately and work here too."
            }
            action={
              <Button size="sm" onClick={() => setForm({ integration: null })}>
                <Plus aria-hidden="true" />
                Add the first tracker
              </Button>
            }
          />
        )}

        {state.status === "ready" && state.value.length > 0 && (
          <TrackerList
            integrations={state.value}
            onPreview={setPreviewing}
            onEdit={(integration) => setForm({ integration })}
            onDelete={setDeleting}
          />
        )}
      </div>

      <TrackerDialog slug={slug} open={form !== null} integration={form?.integration ?? null} onClose={() => setForm(null)} onSaved={saveAndClose} />
      <TrackerPreviewDialog slug={slug} integration={previewing} onClose={() => setPreviewing(null)} />
      <DeleteTrackerDialog slug={slug} target={deleting} onClose={() => setDeleting(null)} onDeleted={reload} />
    </>
  );
}
