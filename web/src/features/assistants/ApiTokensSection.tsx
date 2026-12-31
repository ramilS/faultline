import { Plus } from "lucide-react";
import { useCallback, useState } from "react";
import { toast } from "sonner";

import { type AccessLevel, type ApiToken, ApiError } from "@/api";
import { api } from "@/apiClient";
import { ErrorState } from "@/components/ErrorState";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { messageFor } from "@/errors";
import { useAsyncResource } from "@/hooks/useAsyncResource";

import { grantableAccess } from "./accessLevel";
import { NewTokenDialog, RevokeTokenDialog, TokenRow } from "./apiTokenViews";
import { mcpEndpoint } from "./mcpConnection";

const SCOPE_HINTS: Record<AccessLevel, string> = {
  read: "An assistant can search and read issues and events, and change nothing.",
  read_write: "An assistant can also resolve, ignore, reopen and assign issues through MCP.",
  admin: "An assistant gets admin access to every project through MCP, and cannot read issues or events."
};
const SCOPE_WARNINGS: Record<AccessLevel, string> = {
  read: "Anyone holding it can read every project you can read",
  read_write: "Anyone holding it can read every project you can read and resolve, ignore, reopen or assign their issues",
  admin: "Anyone holding it has admin access to every project"
};

interface ApiTokensSectionProps {
  oauthEnabled: boolean;
  isOwner: boolean;
}

export function ApiTokensSection({ oauthEnabled, isOwner }: ApiTokensSectionProps) {
  const { state, reload } = useAsyncResource<ApiToken[]>(useCallback(() => api.listApiTokens(), []));
  const [pending, setPending] = useState(false);
  const [revokeTarget, setRevokeTarget] = useState<ApiToken | null>(null);
  const [creating, setCreating] = useState(false);

  const revoke = async (token: ApiToken) => {
    setRevokeTarget(null);
    setPending(true);
    try {
      await api.revokeApiToken(token.id);
      toast.success(`Revoked ${token.name}.`);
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
      <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        {oauthEnabled ? (
          <p className="text-muted-foreground text-sm">
            Clients that support MCP sign-in, such as Claude.ai connectors and Claude Code, need no token: give them{" "}
            <code className="font-mono break-all">{mcpEndpoint(window.location.origin)}</code> and approve them in the
            browser.
          </p>
        ) : (
          <span />
        )}
        <Button type="button" size="sm" className="shrink-0 self-start" onClick={() => setCreating(true)}>
          <Plus aria-hidden="true" />
          New token
        </Button>
      </div>

      <NewTokenDialog
        open={creating}
        description="Name it for the client that will use it. It acts on every project you can read."
        placeholder="Claude Code"
        levels={grantableAccess(isOwner)}
        hints={SCOPE_HINTS}
        warnings={SCOPE_WARNINGS}
        mayNeverExpire
        create={(name, expiresInDays, scope) => api.createApiToken(name, expiresInDays, scope)}
        onCreated={() => void reload({ silent: true })}
        onClose={() => setCreating(false)}
      />

      {state.status === "loading" && <Skeleton className="h-12 w-full" />}
      {state.status === "failed" && <ErrorState message={state.message} onRetry={() => void reload()} />}
      {state.status === "ready" &&
        (state.value.length === 0 ? (
          <p className="text-muted-foreground text-sm">You have no API tokens.</p>
        ) : (
          <ul className="divide-border divide-y" aria-label="API tokens">
            {state.value.map((token) => (
              <TokenRow key={token.id} token={token} busy={pending} onRevoke={setRevokeTarget} />
            ))}
          </ul>
        ))}

      <RevokeTokenDialog
        target={revokeTarget}
        pending={pending}
        onRevoke={(token) => void revoke(token)}
        onClose={() => setRevokeTarget(null)}
      />
    </div>
  );
}
