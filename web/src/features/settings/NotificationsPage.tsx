import { BellRing, Plus } from "lucide-react";
import { useCallback, useState } from "react";
import { Navigate, useParams } from "react-router-dom";
import { toast } from "sonner";

import type { NotificationChannel, NotificationScope } from "@/api";
import { NotFoundPage } from "@/app/NotFoundPage";
import { api } from "@/apiClient";
import { EmptyState } from "@/components/EmptyState";
import { ErrorState } from "@/components/ErrorState";
import { PageHeader } from "@/components/PageHeader";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { messageFor } from "@/errors";
import { DeleteNotificationChannelDialog } from "@/features/settings/DeleteNotificationChannelDialog";
import { NotificationAttemptsDialog } from "@/features/settings/NotificationAttemptsDialog";
import { NotificationChannelDialog } from "@/features/settings/NotificationChannelDialog";
import { AllProjectsSection } from "@/features/settings/AllProjectsSection";
import { NotificationChannelList, SharedChannelList } from "@/features/settings/NotificationChannelList";
import { servesProject } from "@/features/settings/notificationChannelFormModel";
import { ProjectMuteRulesCard } from "@/features/settings/ProjectMuteRulesCard";
import { useAsyncResource } from "@/hooks/useAsyncResource";
import { useProjectName } from "@/features/projects/useProjectName";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";

const ALL_PROJECTS_TITLE = "Notifications for all projects";

interface NotificationChannels {
  readonly own: readonly NotificationChannel[];
  readonly shared: readonly NotificationChannel[];
}

async function loadChannels(slug: NotificationScope): Promise<NotificationChannels> {
  if (slug === null) {
    return { own: await api.listNotificationChannels(null), shared: [] };
  }
  const [own, instance] = await Promise.all([api.listNotificationChannels(slug), api.listNotificationChannels(null)]);
  return { own, shared: instance.filter((channel) => servesProject(channel, slug)) };
}

interface ShownDeliveries {
  readonly channel: NotificationChannel;
  readonly scope: NotificationScope;
}

export function NotificationsPage() {
  const { slug } = useParams<{ slug: string }>();
  // The route pattern cannot match without a slug; the guard keeps the type
  // honest instead of forcing a non-null assertion downstream.
  return slug === undefined ? <Navigate to="/projects" replace /> : <ProjectNotificationsScreen slug={slug} />;
}

function ProjectNotificationsScreen({ slug }: { slug: string }) {
  useDocumentTitle(`Notifications · ${useProjectName(slug)}`);
  return <NotificationsScreen slug={slug} />;
}

/** The owner's channels that serve all projects or a chosen list. */
export function InstanceNotificationsPage() {
  useDocumentTitle("Notifications · all projects");
  return <NotificationsScreen slug={null} />;
}

function NotificationsScreen({ slug }: { slug: NotificationScope }) {
  const { state, reload } = useAsyncResource<NotificationChannels>(useCallback(() => loadChannels(slug), [slug]));
  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<NotificationChannel | null>(null);
  const [deleting, setDeleting] = useState<NotificationChannel | null>(null);
  const [testingId, setTestingId] = useState<number | null>(null);
  const [showingDeliveries, setShowingDeliveries] = useState<ShownDeliveries | null>(null);
  const deliveriesScope = showingDeliveries?.scope ?? null;
  const loadAttempts = useCallback((channelId: number) => api.listNotificationAttempts(deliveriesScope, channelId), [deliveriesScope]);

  const openCreateForm = () => {
    setEditing(null);
    setFormOpen(true);
  };

  const openEditForm = (channel: NotificationChannel) => {
    setEditing(channel);
    setFormOpen(true);
  };

  const closeForm = () => {
    setFormOpen(false);
    setEditing(null);
  };

  const saveAndClose = async () => {
    closeForm();
    await reload({ silent: true });
  };

  // A test reports through a toast: it changes nothing stored, and the
  // destination's own refusal (a wrong chat id, a revoked token) is exactly
  // what the owner needs to read.
  const sendTest = async (channel: NotificationChannel) => {
    setTestingId(channel.id);
    try {
      await api.testNotificationChannel(slug, channel.id);
      toast.success(`Test message sent to ${channel.name}.`);
    } catch (caught) {
      toast.error(`Test message to ${channel.name} failed: ${messageFor(caught)}`);
    } finally {
      setTestingId(null);
    }
  };

  if (state.status === "failed" && state.notFound) {
    return <NotFoundPage />;
  }

  const channels = state.status === "ready" ? state.value : null;
  const hasOwn = channels !== null && channels.own.length > 0;
  const hasShared = channels !== null && channels.shared.length > 0;
  const isEmpty = channels !== null && !hasOwn && !hasShared;
  const newChannelButton = (
    <Button size="sm" onClick={openCreateForm}>
      <Plus aria-hidden="true" />
      New channel
    </Button>
  );

  return (
    <>
      <PageHeader
        title={slug === null ? ALL_PROJECTS_TITLE : "Notifications"}
        description={
          slug === null
            ? "Channels that serve every project, or the ones you choose, with the same triggers and filters as a project's own channels."
            : "Get a Telegram message or a webhook call when an issue first appears or a resolved one comes back."
        }
      >
        {(hasOwn || hasShared) && newChannelButton}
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
            icon={BellRing}
            title="No notification channels yet"
            description={
              slug === null
                ? "Add a channel here to hear about several projects in one place. A project's mute rules still apply to it."
                : "Add a Telegram chat or a webhook, and Faultline will post there when this project gets a new issue or a regression. Filters per channel keep staging noise out of the production chat."
            }
            action={newChannelButton}
          />
        )}

        {hasOwn && (
          <NotificationChannelList
            channels={channels.own}
            testingId={testingId}
            onTest={(channel) => void sendTest(channel)}
            onShowDeliveries={(channel) => setShowingDeliveries({ channel, scope: slug })}
            onEdit={openEditForm}
            onDelete={setDeleting}
          />
        )}

        {hasShared && (
          <AllProjectsSection to="/settings/notifications" page={ALL_PROJECTS_TITLE}>
            <SharedChannelList
              channels={channels.shared}
              onShowDeliveries={(channel) => setShowingDeliveries({ channel, scope: null })}
            />
          </AllProjectsSection>
        )}

        {channels !== null && slug !== null && <ProjectMuteRulesCard slug={slug} />}
      </div>

      <NotificationChannelDialog slug={slug} open={formOpen} channel={editing} onClose={closeForm} onSaved={saveAndClose} />

      <NotificationAttemptsDialog channel={showingDeliveries?.channel ?? null} load={loadAttempts} onClose={() => setShowingDeliveries(null)} />

      <DeleteNotificationChannelDialog slug={slug} target={deleting} onClose={() => setDeleting(null)} onDeleted={reload} />
    </>
  );
}
