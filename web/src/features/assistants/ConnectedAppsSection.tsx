import { useCallback, useState } from "react";
import { toast } from "sonner";

import { ApiError, type ConnectedApp } from "@/api";
import { api } from "@/apiClient";
import { ErrorState } from "@/components/ErrorState";
import { RelativeTime } from "@/components/RelativeTime";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle
} from "@/components/ui/dialog";
import { Skeleton } from "@/components/ui/skeleton";
import { messageFor } from "@/errors";
import { useAsyncResource } from "@/hooks/useAsyncResource";

import { ACCESS_LABELS, grantedAccess } from "./accessLevel";
import { mcpEndpoint } from "./mcpConnection";

interface AppRowProps {
  app: ConnectedApp;
  busy: boolean;
  onRevoke: (app: ConnectedApp) => void;
}

function AppRow({ app, busy, onRevoke }: AppRowProps) {
  return (
    <li className="flex items-start justify-between gap-4 py-3">
      <div className="min-w-0 space-y-1">
        <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
          <span className="break-all">{app.client_name}</span>
          {app.client_host !== null ? (
            <span className="text-muted-foreground font-mono text-xs">{app.client_host}</span>
          ) : (
            <Badge variant="secondary">Unverified</Badge>
          )}
          <Badge variant="outline">{ACCESS_LABELS[grantedAccess(app.scope)]}</Badge>
        </p>
        <p className="text-muted-foreground flex flex-wrap gap-x-4 text-xs">
          <span>{app.last_used_at === null ? "Never used" : <>Last used <RelativeTime iso={app.last_used_at} /></>}</span>
          <span>
            Connected <RelativeTime iso={app.created_at} />
          </span>
        </p>
      </div>
      <Button variant="outline" size="sm" disabled={busy} onClick={() => onRevoke(app)} aria-label={`Disconnect ${app.client_name}`}>
        Disconnect
      </Button>
    </li>
  );
}

export function ConnectedAppsSection() {
  const { state, reload } = useAsyncResource<ConnectedApp[]>(useCallback(() => api.listConnectedApps(), []));
  const [pending, setPending] = useState(false);
  const [revokeTarget, setRevokeTarget] = useState<ConnectedApp | null>(null);

  const revoke = async (app: ConnectedApp) => {
    setRevokeTarget(null);
    setPending(true);
    try {
      await api.revokeConnectedApp(app.id);
      toast.success(`Disconnected ${app.client_name}.`);
    } catch (caught) {
      if (!(caught instanceof ApiError && caught.status === 404)) {
        toast.error(messageFor(caught));
      }
    } finally {
      setPending(false);
      await reload({ silent: true });
    }
  };

  return (
    <div className="space-y-3">
      <p className="text-muted-foreground text-sm">
        To connect a client that supports MCP sign-in, such as Claude.ai connectors or Claude Code, give it{" "}
        <code className="font-mono wrap-break-word">{mcpEndpoint(window.location.origin)}</code> and approve it in the browser.
      </p>
      {state.status === "loading" && <Skeleton className="h-12 w-full" />}
      {state.status === "failed" && <ErrorState message={state.message} onRetry={() => void reload()} />}
      {state.status === "ready" &&
        (state.value.length === 0 ? (
          <p className="text-muted-foreground text-sm">No apps are connected to your account.</p>
        ) : (
          <ul className="divide-border divide-y" aria-label="Connected apps">
            {state.value.map((app) => (
              <AppRow key={app.id} app={app} busy={pending} onRevoke={setRevokeTarget} />
            ))}
          </ul>
        ))}

      <Dialog open={revokeTarget !== null} onOpenChange={(open) => !open && setRevokeTarget(null)}>
        {revokeTarget !== null && (
          <DialogContent>
            <DialogHeader>
              <DialogTitle>Disconnect {revokeTarget.client_name}?</DialogTitle>
              <DialogDescription>
                The app loses access at once and has to be approved again to reconnect.
              </DialogDescription>
            </DialogHeader>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setRevokeTarget(null)}>
                Cancel
              </Button>
              <Button type="button" variant="destructive" disabled={pending} onClick={() => void revoke(revokeTarget)}>
                Disconnect
              </Button>
            </DialogFooter>
          </DialogContent>
        )}
      </Dialog>
    </div>
  );
}
