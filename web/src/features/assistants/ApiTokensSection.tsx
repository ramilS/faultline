import { Plus } from "lucide-react";
import { useCallback, useState } from "react";
import { toast } from "sonner";

import { type AccessLevel, type ApiToken, ApiError } from "@/api";
import { api } from "@/apiClient";
import { ErrorState } from "@/components/ErrorState";
import { SettingsCard } from "@/components/SettingsCard";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { messageFor } from "@/errors";
import { useAsyncResource } from "@/hooks/useAsyncResource";

import { grantableAccess } from "./accessLevel";
import { NewTokenDialog, RevokeTokenDialog, TokenRow } from "./apiTokenViews";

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

function tokensDescription(oauthEnabled: boolean, isOwner: boolean): string {
  const audience = oauthEnabled ? "For AI assistants that cannot sign in with the browser." : "For connecting AI assistants.";
  const unattended = isOwner ? "create an agent below" : "ask an owner to create an agent";
  return `${audience} A token acts as you, with the access you choose, and sees exactly the projects you see. For work without a person at hand, ${unattended} instead.`;
}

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
    <SettingsCard
      id="api-tokens"
      title="Personal MCP tokens"
      description={tokensDescription(oauthEnabled, isOwner)}
      action={
        <Button type="button" size="sm" onClick={() => setCreating(true)}>
          <Plus aria-hidden="true" />
          New token
        </Button>
      }
    >
      <NewTokenDialog
        open={creating}
        description="Name it for the client that will use it. It acts on every project you can read."
        placeholder="Claude Code"
        levels={grantableAccess(isOwner)}
        hints={SCOPE_HINTS}
        warnings={SCOPE_WARNINGS}
        create={(name, expiresInDays, scope) => api.createApiToken(name, expiresInDays, scope)}
        onCreated={() => void reload({ silent: true })}
        onClose={() => setCreating(false)}
      />

      {state.status === "loading" && <Skeleton className="h-12 w-full" />}
      {state.status === "failed" && <ErrorState message={state.message} onRetry={() => void reload()} />}
      {state.status === "ready" &&
        (state.value.length === 0 ? (
          <p className="text-muted-foreground text-sm">You have no personal MCP tokens.</p>
        ) : (
          <ul className="divide-border divide-y" aria-label="Personal MCP tokens">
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
    </SettingsCard>
  );
}
