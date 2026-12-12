import { Check, Copy, Plus, TriangleAlert } from "lucide-react";
import { useCallback, useState, type FormEvent } from "react";
import { toast } from "sonner";

import { type ApiToken, type ApiTokenScope, ApiError } from "@/api";
import { api } from "@/apiClient";
import { ErrorState } from "@/components/ErrorState";
import { RelativeTime } from "@/components/RelativeTime";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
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
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { messageFor } from "@/errors";
import { tokenPrefixLabel } from "@/features/settings/artifactTokenLabel";
import { useAsyncResource } from "@/hooks/useAsyncResource";
import { copyToClipboard } from "@/lib/clipboard";
import { absoluteTime } from "@/lib/time";

import { claudeCodeCommand, mcpEndpoint } from "./mcpConnection";

/** The server's limit on a token name. */
const MAX_NAME_LENGTH = 100;

const NO_EXPIRY = "never";
const DEFAULT_LIFETIME = "90";
/** The server accepts 1 to 365 days, or no expiry. */
const LIFETIMES = [
  { value: "30", label: "30 days" },
  { value: "90", label: "90 days" },
  { value: "365", label: "1 year" },
  { value: NO_EXPIRY, label: "No expiry" }
] as const;

const DEFAULT_SCOPE: ApiTokenScope = "read";
const SCOPES = [
  { value: "read", label: "Read only" },
  { value: "read_write", label: "Read and write" }
] as const satisfies readonly { value: ApiTokenScope; label: string }[];

function isScope(value: string): value is ApiTokenScope {
  return SCOPES.some((option) => option.value === value);
}

function expiresInDays(lifetime: string): number | null {
  return lifetime === NO_EXPIRY ? null : Number(lifetime);
}

function isExpired(token: ApiToken, now: Date): boolean {
  return token.expires_at !== null && new Date(token.expires_at) <= now;
}

interface RevealedApiTokenProps {
  rawToken: string;
  scope: ApiTokenScope;
}

function RevealedApiToken({ rawToken, scope }: RevealedApiTokenProps) {
  const command = claudeCodeCommand(window.location.origin, rawToken);
  return (
    <Alert className="border-level-warning/40 bg-level-warning-surface">
      <TriangleAlert className="text-level-warning" aria-hidden="true" />
      <AlertTitle>New API token created</AlertTitle>
      <AlertDescription>
        <p>
          It cannot be retrieved later. Anyone holding it can read every project you can read
          {scope === "read_write" && " and resolve, ignore, reopen or assign their issues"} until it is revoked.
        </p>
        <div className="mt-3 flex w-full items-center gap-2">
          <code
            aria-label="API token"
            className="bg-muted min-w-0 flex-1 rounded-md px-3 py-2 font-mono text-xs break-all select-all"
          >
            {rawToken}
          </code>
          <Button type="button" variant="outline" size="sm" onClick={() => void copyToClipboard(rawToken, "API token")}>
            <Copy aria-hidden="true" />
            Copy
          </Button>
        </div>
        <p className="mt-3 text-xs">
          Connect Claude Code with the MCP endpoint{" "}
          <code className="font-mono break-all">{mcpEndpoint(window.location.origin)}</code>:
        </p>
        <div className="mt-1 flex w-full items-center gap-2">
          <code
            aria-label="Claude Code command"
            className="bg-muted min-w-0 flex-1 rounded-md px-3 py-2 font-mono text-xs break-all select-all"
          >
            {command}
          </code>
          <Button type="button" variant="outline" size="sm" onClick={() => void copyToClipboard(command, "Command")}>
            <Copy aria-hidden="true" />
            Copy
          </Button>
        </div>
      </AlertDescription>
    </Alert>
  );
}

interface TokenRowProps {
  token: ApiToken;
  busy: boolean;
  onRevoke: (token: ApiToken) => void;
}

function TokenRow({ token, busy, onRevoke }: TokenRowProps) {
  const revoked = token.revoked_at !== null;
  const expired = !revoked && isExpired(token, new Date());
  return (
    <li className="flex items-start justify-between gap-4 py-3">
      <div className="min-w-0 space-y-1">
        <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
          <span className="break-all">{token.name}</span>
          <span className="text-muted-foreground font-mono text-xs">{tokenPrefixLabel(token.token_prefix)}</span>
          <Badge variant="outline">{token.scope === "read_write" ? "Read and write" : "Read only"}</Badge>
          {revoked && <Badge variant="secondary">Revoked</Badge>}
          {expired && <Badge variant="secondary">Expired</Badge>}
        </p>
        <p className="text-muted-foreground text-xs">
          {token.last_used_at === null ? "Never used" : <>Last used <RelativeTime iso={token.last_used_at} /></>} ·
          created <RelativeTime iso={token.created_at} /> ·{" "}
          {token.expires_at === null ? "no expiry" : `expires ${absoluteTime(token.expires_at)}`}
        </p>
      </div>
      {!revoked && !expired && (
        <Button variant="outline" size="sm" disabled={busy} onClick={() => onRevoke(token)} aria-label={`Revoke ${token.name}`}>
          Revoke
        </Button>
      )}
    </li>
  );
}

interface ApiTokensSectionProps {
  oauthEnabled: boolean;
}

export function ApiTokensSection({ oauthEnabled }: ApiTokensSectionProps) {
  const { state, reload } = useAsyncResource<ApiToken[]>(useCallback(() => api.listApiTokens(), []));
  const [name, setName] = useState("");
  const [lifetime, setLifetime] = useState<string>(DEFAULT_LIFETIME);
  const [scope, setScope] = useState<ApiTokenScope>(DEFAULT_SCOPE);
  const [nameError, setNameError] = useState<string | null>(null);
  const [pending, setPending] = useState(false);
  const [revealed, setRevealed] = useState<string | null>(null);
  const [revokeTarget, setRevokeTarget] = useState<ApiToken | null>(null);
  const [creating, setCreating] = useState(false);

  const openCreate = () => {
    setName("");
    setLifetime(DEFAULT_LIFETIME);
    setScope(DEFAULT_SCOPE);
    setNameError(null);
    setRevealed(null);
    setCreating(true);
  };
  const closeCreate = () => {
    setCreating(false);
    setRevealed(null);
  };

  const create = async (event: FormEvent) => {
    event.preventDefault();
    const trimmed = name.trim();
    if (trimmed === "") {
      setNameError("Name it for the client that will use it, such as Claude Code.");
      return;
    }
    if (trimmed.length > MAX_NAME_LENGTH) {
      setNameError(`Keep the name to ${MAX_NAME_LENGTH} characters.`);
      return;
    }
    setNameError(null);
    setPending(true);
    try {
      const created = await api.createApiToken(trimmed, expiresInDays(lifetime), scope);
      setRevealed(created.raw_token);
      await reload({ silent: true });
    } catch (caught) {
      setNameError(messageFor(caught));
    } finally {
      setPending(false);
    }
  };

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
        <Button type="button" size="sm" className="shrink-0 self-start" onClick={openCreate}>
          <Plus aria-hidden="true" />
          New token
        </Button>
      </div>

      <Dialog open={creating} onOpenChange={(open) => !open && closeCreate()}>
        {creating && (
          <DialogContent
            className="max-h-[90dvh] overflow-y-auto sm:max-w-md"
            showCloseButton={revealed === null}
            onInteractOutside={(event) => revealed !== null && event.preventDefault()}
            onEscapeKeyDown={(event) => revealed !== null && event.preventDefault()}
          >
            <DialogHeader>
              <DialogTitle>{revealed === null ? "New API token" : "Copy your token"}</DialogTitle>
              <DialogDescription>
                {revealed === null
                  ? "Name it for the client that will use it. It acts on every project you can read."
                  : "It is shown only once. Copy it before you close this window."}
              </DialogDescription>
            </DialogHeader>
            {revealed !== null ? (
              <>
                <RevealedApiToken rawToken={revealed} scope={scope} />
                <DialogFooter>
                  <Button type="button" onClick={closeCreate}>
                    <Check aria-hidden="true" />
                    I have stored it
                  </Button>
                </DialogFooter>
              </>
            ) : (
              <form onSubmit={(event) => void create(event)} noValidate className="space-y-4">
                <div className="space-y-2">
                  <Label htmlFor="api-token-name">Token name</Label>
                  <Input
                    id="api-token-name"
                    value={name}
                    autoFocus
                    onChange={(event) => {
                      setName(event.target.value);
                      setNameError(null);
                    }}
                    placeholder="Claude Code"
                    aria-invalid={nameError !== null}
                    aria-describedby={nameError === null ? undefined : "api-token-name-error"}
                  />
                  {nameError !== null && (
                    <p id="api-token-name-error" role="alert" className="text-destructive text-sm">
                      {nameError}
                    </p>
                  )}
                </div>
                <div className="space-y-2">
                  <Label htmlFor="api-token-lifetime">Expires after</Label>
                  <Select value={lifetime} onValueChange={setLifetime}>
                    <SelectTrigger id="api-token-lifetime" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {LIFETIMES.map((option) => (
                        <SelectItem key={option.value} value={option.value}>
                          {option.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <div className="space-y-2">
                  <Label htmlFor="api-token-scope">Access</Label>
                  <Select value={scope} onValueChange={(value) => isScope(value) && setScope(value)}>
                    <SelectTrigger id="api-token-scope" className="w-full" aria-describedby="api-token-scope-hint">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {SCOPES.map((option) => (
                        <SelectItem key={option.value} value={option.value}>
                          {option.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <p id="api-token-scope-hint" className="text-muted-foreground text-xs">
                    {scope === "read_write"
                      ? "An assistant can also resolve, ignore, reopen and assign issues through MCP."
                      : "An assistant can search and read issues and events, and change nothing."}
                  </p>
                </div>
                <DialogFooter>
                  <Button type="button" variant="outline" onClick={closeCreate}>
                    Cancel
                  </Button>
                  <Button type="submit" disabled={pending}>
                    Create token
                  </Button>
                </DialogFooter>
              </form>
            )}
          </DialogContent>
        )}
      </Dialog>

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

      <Dialog open={revokeTarget !== null} onOpenChange={(open) => !open && setRevokeTarget(null)}>
        {revokeTarget !== null && (
          <DialogContent>
            <DialogHeader>
              <DialogTitle>Revoke {revokeTarget.name}?</DialogTitle>
              <DialogDescription>
                Clients using this token stop working at once. Revoking cannot be undone.
              </DialogDescription>
            </DialogHeader>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setRevokeTarget(null)}>
                Cancel
              </Button>
              <Button type="button" variant="destructive" disabled={pending} onClick={() => void revoke(revokeTarget)}>
                Revoke token
              </Button>
            </DialogFooter>
          </DialogContent>
        )}
      </Dialog>
    </div>
  );
}
