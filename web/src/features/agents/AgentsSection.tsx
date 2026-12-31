import { Bot, Plus } from "lucide-react";
import { useCallback, useState } from "react";
import { toast } from "sonner";

import type { AccessLevel, Agent, ApiToken } from "@/api";
import { api } from "@/apiClient";
import { ErrorState } from "@/components/ErrorState";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { isNotFound, messageFor } from "@/errors";
import { NewTokenDialog, RevokeTokenDialog, TokenRow } from "@/features/account/apiTokenViews";
import { useAsyncResource } from "@/hooks/useAsyncResource";

import { CreateAgentDialog } from "./CreateAgentDialog";
import { DisableAgentDialog } from "./DisableAgentDialog";

const LEVELS: readonly AccessLevel[] = ["read", "read_write"];
const HINTS: Record<AccessLevel, string> = {
  read: "The agent can search and read issues and events, and change nothing.",
  read_write:
    "The agent can also change the status, assignee and title of issues without asking anyone. Text planted in an event can steer it, so give this only to an agent whose job needs it.",
  admin: ""
};
const WARNINGS: Record<AccessLevel, string> = {
  read: "Anyone holding it can read every project of this agent",
  read_write: "Anyone holding it can read every project of this agent and change the status, assignee and title of their issues",
  admin: ""
};

export function AgentsSection() {
  const { state, reload } = useAsyncResource<Agent[]>(useCallback(() => api.listAgents(), []));
  const [tokenOwner, setTokenOwner] = useState<Agent | null>(null);
  const [disableTarget, setDisableTarget] = useState<Agent | null>(null);
  const [revokeTarget, setRevokeTarget] = useState<{ agent: Agent; token: ApiToken } | null>(null);
  const [pending, setPending] = useState(false);
  const refresh = () => void reload({ silent: true });

  const change = async (action: () => Promise<unknown>, done: string) => {
    setPending(true);
    try {
      await action();
      toast.success(done);
    } catch (caught) {
      if (!isNotFound(caught)) {
        toast.error(messageFor(caught));
      }
    } finally {
      setPending(false);
      refresh();
    }
  };

  const revoke = (token: ApiToken) => {
    if (revokeTarget === null) {
      return;
    }
    const { agent } = revokeTarget;
    setRevokeTarget(null);
    void change(() => api.revokeAgentToken(agent.id, token.id), `Revoked ${token.name}.`);
  };

  return (
    <section aria-labelledby="agents-heading" className="space-y-2 pt-4">
      <div className="flex items-start justify-between gap-4">
        <div>
          <h2 id="agents-heading" className="text-sm font-semibold">
            Agents
          </h2>
          <p className="text-muted-foreground text-sm">
            AI agents that work with issues over MCP without a person at hand. They cannot sign in.
          </p>
        </div>
        <CreateAgentDialog onCreated={refresh} />
      </div>

      {state.status === "loading" && <Skeleton className="h-12 w-full" />}
      {state.status === "failed" && <ErrorState message={state.message} onRetry={() => void reload()} />}
      {state.status === "ready" && state.value.length === 0 && (
        <p className="text-muted-foreground text-sm">No agents yet.</p>
      )}
      {state.status === "ready" && state.value.length > 0 && (
        <ul className="space-y-3" aria-label="Agents">
          {state.value.map((agent) => (
            <AgentCard
              key={agent.id}
              agent={agent}
              busy={pending}
              onNewToken={() => setTokenOwner(agent)}
              onRevoke={(token) => setRevokeTarget({ agent, token })}
              onDisable={() => setDisableTarget(agent)}
              onEnable={() => void change(() => api.patchUser(agent.id, { deactivated: false }), `Enabled ${agent.name}.`)}
            />
          ))}
        </ul>
      )}

      {tokenOwner !== null && (
        <NewTokenDialog
          open
          description={`Name it for where the agent runs. It reaches the projects of ${tokenOwner.name} over MCP.`}
          placeholder="Nightly triage"
          levels={LEVELS}
          hints={HINTS}
          warnings={WARNINGS}
          mayNeverExpire={false}
          create={(name, expiresInDays, scope) => api.createAgentToken(tokenOwner.id, name, expiresInDays, scope)}
          onCreated={refresh}
          onClose={() => setTokenOwner(null)}
        />
      )}
      <RevokeTokenDialog
        target={revokeTarget?.token ?? null}
        pending={pending}
        onRevoke={revoke}
        onClose={() => setRevokeTarget(null)}
      />
      <DisableAgentDialog
        target={disableTarget}
        onDisable={(agent) => {
          setDisableTarget(null);
          void change(() => api.patchUser(agent.id, { deactivated: true }), `Disabled ${agent.name}.`);
        }}
        onClose={() => setDisableTarget(null)}
      />
    </section>
  );
}

interface AgentCardProps {
  agent: Agent;
  busy: boolean;
  onNewToken: () => void;
  onRevoke: (token: ApiToken) => void;
  onDisable: () => void;
  onEnable: () => void;
}

function AgentCard({ agent, busy, onNewToken, onRevoke, onDisable, onEnable }: AgentCardProps) {
  const disabled = agent.deactivated_at !== null;
  return (
    <li className="rounded-md border p-4" aria-label={agent.name}>
      <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div className="min-w-0 space-y-1">
          <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
            <Bot className="size-4" aria-hidden="true" />
            <span className="break-all">{agent.name}</span>
            {disabled && <Badge variant="secondary">Disabled</Badge>}
          </p>
          <p className="text-muted-foreground text-sm">
            {agent.projects.length === 0
              ? "Reads no projects. Add it to a group that has some."
              : `Reads ${agent.projects.map((project) => project.name).join(", ")}`}
          </p>
        </div>
        <div className="flex shrink-0 gap-2">
          {disabled ? (
            <Button type="button" size="sm" disabled={busy} onClick={onEnable} aria-label={`Enable ${agent.name}`}>
              Enable
            </Button>
          ) : (
            <>
              <Button type="button" variant="outline" size="sm" onClick={onNewToken} aria-label={`New token for ${agent.name}`}>
                <Plus aria-hidden="true" />
                New token
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="text-destructive hover:text-destructive"
                disabled={busy}
                onClick={onDisable}
                aria-label={`Disable ${agent.name}`}
              >
                Disable
              </Button>
            </>
          )}
        </div>
      </div>
      {agent.tokens.length > 0 && (
        <ul className="divide-border mt-2 divide-y" aria-label={`Tokens of ${agent.name}`}>
          {agent.tokens.map((token) => (
            <TokenRow key={token.id} token={token} busy={busy} onRevoke={onRevoke} />
          ))}
        </ul>
      )}
    </li>
  );
}
