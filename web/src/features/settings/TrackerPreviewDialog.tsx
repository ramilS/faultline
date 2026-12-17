import { useCallback } from "react";

import type { TrackerIntegration, TrackerPreview } from "@/api";
import { api } from "@/apiClient";
import { ErrorState } from "@/components/ErrorState";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Skeleton } from "@/components/ui/skeleton";
import { formatPreviewBody } from "@/features/settings/trackerFormModel";
import { useAsyncResource } from "@/hooks/useAsyncResource";

interface TrackerPreviewDialogProps {
  slug: string | null;
  integration: TrackerIntegration | null;
  onClose: () => void;
}

export function TrackerPreviewDialog({ slug, integration, onClose }: TrackerPreviewDialogProps) {
  return (
    <Dialog
      open={integration !== null}
      onOpenChange={(next) => {
        if (!next) {
          onClose();
        }
      }}
    >
      {integration !== null && (
        <DialogContent className="sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>Request to {integration.name}</DialogTitle>
            <DialogDescription>What Faultline would send for a sample issue, without the token and headers. Nothing is sent.</DialogDescription>
          </DialogHeader>
          <PreviewedRequest slug={slug} integrationId={integration.id} />
        </DialogContent>
      )}
    </Dialog>
  );
}

function PreviewedRequest({ slug, integrationId }: { slug: string | null; integrationId: number }) {
  const { state, reload } = useAsyncResource<TrackerPreview>(
    useCallback(() => api.previewTrackerIntegration(slug, integrationId), [slug, integrationId])
  );
  if (state.status === "loading") {
    return <Skeleton className="h-48 w-full" />;
  }
  if (state.status === "failed") {
    return <ErrorState className="py-8" message={state.message} onRetry={() => void reload()} />;
  }
  return (
    <div className="min-w-0 space-y-2">
      <p className="font-mono text-xs break-all">
        {state.value.method} {state.value.url}
      </p>
      <pre tabIndex={0} aria-label="Request body" className="bg-muted max-h-[50vh] overflow-auto rounded-md p-3 font-mono text-xs break-words whitespace-pre-wrap">
        {formatPreviewBody(state.value.body)}
      </pre>
    </div>
  );
}
