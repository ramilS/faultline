import { useCallback, useState } from "react";
import { toast } from "sonner";

import { type AccountSession, ApiError } from "@/api";
import { api } from "@/apiClient";
import { ErrorState } from "@/components/ErrorState";
import { RelativeTime } from "@/components/RelativeTime";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { messageFor } from "@/errors";
import { useAsyncResource } from "@/hooks/useAsyncResource";
import { describeUserAgent } from "@/lib/userAgent";

interface SessionRowProps {
  session: AccountSession;
  busy: boolean;
  onRevoke: (session: AccountSession) => void;
}

function SessionRow({ session, busy, onRevoke }: SessionRowProps) {
  const label = describeUserAgent(session.user_agent);
  return (
    <li className="flex items-start justify-between gap-4 py-3">
      <div className="min-w-0 space-y-1">
        <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
          <span className="break-all" title={session.user_agent === "" ? undefined : session.user_agent}>
            {label}
          </span>
          {session.current && <Badge variant="secondary">This device</Badge>}
        </p>
        <p className="text-muted-foreground text-xs">
          Last active <RelativeTime iso={session.last_seen_at} /> · signed in <RelativeTime iso={session.created_at} />
        </p>
      </div>
      {!session.current && (
        <Button
          variant="outline"
          size="sm"
          disabled={busy}
          onClick={() => onRevoke(session)}
          aria-label={`Sign out ${label}`}
        >
          Sign out
        </Button>
      )}
    </li>
  );
}

export function SessionsSection() {
  const { state, reload } = useAsyncResource<AccountSession[]>(useCallback(() => api.listSessions(), []));
  const [pending, setPending] = useState(false);

  const act = async (operation: () => Promise<void>, success: string) => {
    setPending(true);
    try {
      await operation();
      toast.success(success);
    } catch (caught) {
      if (!(caught instanceof ApiError && caught.status === 404)) {
        toast.error(messageFor(caught));
      }
    } finally {
      setPending(false);
      await reload({ silent: true });
    }
  };

  const revoke = (session: AccountSession) =>
    void act(() => api.revokeSession(session.id), `Signed out ${describeUserAgent(session.user_agent)}.`);
  const revokeOthers = () => void act(() => api.revokeOtherSessions(), "Signed out of every other session.");

  if (state.status === "loading") {
    return (
      <div className="space-y-2">
        {[0, 1].map((row) => (
          <Skeleton key={row} className="h-12 w-full" />
        ))}
      </div>
    );
  }

  if (state.status === "failed") {
    return <ErrorState message={state.message} onRetry={() => void reload()} />;
  }

  const hasOthers = state.value.some((session) => !session.current);

  return (
    <div className="space-y-3">
      <ul className="divide-border divide-y" aria-label="Active sessions">
        {state.value.map((session) => (
          <SessionRow key={session.id} session={session} busy={pending} onRevoke={revoke} />
        ))}
      </ul>
      {hasOthers ? (
        <Button variant="outline" size="sm" disabled={pending} onClick={revokeOthers}>
          Sign out of all other sessions
        </Button>
      ) : (
        <p className="text-muted-foreground text-sm">You are not signed in anywhere else.</p>
      )}
    </div>
  );
}
