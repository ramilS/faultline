import { History } from "lucide-react";
import { useCallback } from "react";

import type { NotificationAttempt, NotificationAttemptOutcome, NotificationChannel } from "@/api";
import { EmptyState } from "@/components/EmptyState";
import { ErrorState } from "@/components/ErrorState";
import { RelativeTime } from "@/components/RelativeTime";
import { Badge } from "@/components/ui/badge";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Skeleton } from "@/components/ui/skeleton";
import { useAsyncResource } from "@/hooks/useAsyncResource";

interface NotificationAttemptsDialogProps {
  /** null closes the dialog. */
  channel: NotificationChannel | null;
  load: (channelId: number) => Promise<NotificationAttempt[]>;
  onClose: () => void;
}

export function NotificationAttemptsDialog({ channel, load, onClose }: NotificationAttemptsDialogProps) {
  return (
    <Dialog
      open={channel !== null}
      onOpenChange={(next) => {
        if (!next) {
          onClose();
        }
      }}
    >
      {channel !== null && (
        <DialogContent className="sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>Deliveries to {channel.name}</DialogTitle>
            <DialogDescription>
              The last 100 send attempts, newest first, with what the destination answered. Secrets are blanked from replies.
            </DialogDescription>
          </DialogHeader>
          <AttemptList key={channel.id} channelId={channel.id} load={load} />
        </DialogContent>
      )}
    </Dialog>
  );
}

function AttemptList({ channelId, load }: { channelId: number; load: (channelId: number) => Promise<NotificationAttempt[]> }) {
  const { state, reload } = useAsyncResource<NotificationAttempt[]>(useCallback(() => load(channelId), [load, channelId]));
  if (state.status === "loading") {
    return (
      <div className="space-y-2">
        {[0, 1, 2].map((row) => (
          <Skeleton key={row} className="h-12 w-full" />
        ))}
      </div>
    );
  }
  if (state.status === "failed") {
    return <ErrorState message={state.message} onRetry={() => void reload()} />;
  }
  if (state.value.length === 0) {
    return <EmptyState icon={History} title="Nothing sent yet" description="Attempts appear here once a notification or a test message is sent." />;
  }
  return (
    <ol className="max-h-[60vh] space-y-2 overflow-y-auto">
      {state.value.map((attempt) => (
        <AttemptRow key={attempt.id} attempt={attempt} />
      ))}
    </ol>
  );
}

const OUTCOMES: Record<NotificationAttemptOutcome, { label: string; variant: "secondary" | "outline" | "destructive" }> = {
  sent: { label: "Delivered", variant: "secondary" },
  retried: { label: "Will retry", variant: "outline" },
  abandoned: { label: "Gave up", variant: "destructive" },
  test_failed: { label: "Test failed", variant: "destructive" }
};

function AttemptRow({ attempt }: { attempt: NotificationAttempt }) {
  const outcome = OUTCOMES[attempt.outcome];
  return (
    <li className="rounded-md border p-3 text-xs">
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant={outcome.variant}>{outcome.label}</Badge>
        <code className="font-mono">{attempt.event}</code>
        {attempt.status_code !== null && <span className="font-mono">HTTP {attempt.status_code}</span>}
        <span className="text-muted-foreground">attempt {attempt.attempt}</span>
        <span className="text-muted-foreground ml-auto">
          <RelativeTime iso={attempt.attempted_at} />
        </span>
      </div>
      {attempt.error !== null && <p className="text-destructive mt-2 break-words">{attempt.error}</p>}
      {attempt.response_body !== "" && (
        <details className="mt-2">
          <summary className="text-muted-foreground cursor-pointer">Response body</summary>
          <pre className="bg-muted mt-1 max-h-48 overflow-auto rounded p-2 font-mono break-all whitespace-pre-wrap">{attempt.response_body}</pre>
        </details>
      )}
    </li>
  );
}
