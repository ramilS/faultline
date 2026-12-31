import { Check, Copy, TriangleAlert } from "lucide-react";
import { useState, type FormEvent } from "react";

import type { AccessLevel, ApiToken, CreatedApiToken } from "@/api";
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
import { messageFor } from "@/errors";
import { tokenPrefixLabel } from "@/features/settings/artifactTokenLabel";
import { copyToClipboard } from "@/lib/clipboard";
import { absoluteTime } from "@/lib/time";

import { AccessSelect } from "./AccessSelect";
import { ACCESS_LABELS } from "./accessLevel";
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

const EXPIRES_SOON_MS = 14 * 24 * 60 * 60 * 1000;

function expiresInDays(lifetime: string): number | null {
  return lifetime === NO_EXPIRY ? null : Number(lifetime);
}

function expiresWithin(token: ApiToken, milliseconds: number): boolean {
  return token.expires_at !== null && new Date(token.expires_at).getTime() - Date.now() <= milliseconds;
}

interface RevealedApiTokenProps {
  rawToken: string;
  warning: string;
}

function RevealedApiToken({ rawToken, warning }: RevealedApiTokenProps) {
  const command = claudeCodeCommand(window.location.origin, rawToken);
  return (
    <Alert className="border-level-warning/40 bg-level-warning-surface">
      <TriangleAlert className="text-level-warning" aria-hidden="true" />
      <AlertTitle>New API token created</AlertTitle>
      <AlertDescription>
        <p>
          It cannot be retrieved later. {warning} until it is revoked.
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

export function TokenRow({ token, busy, onRevoke }: TokenRowProps) {
  const revoked = token.revoked_at !== null;
  const expired = !revoked && expiresWithin(token, 0);
  return (
    <li className="flex items-start justify-between gap-4 py-3">
      <div className="min-w-0 space-y-1">
        <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
          <span className="break-all">{token.name}</span>
          <span className="text-muted-foreground font-mono text-xs">{tokenPrefixLabel(token.token_prefix)}</span>
          <Badge variant="outline">{ACCESS_LABELS[token.scope]}</Badge>
          {revoked && <Badge variant="secondary">Revoked</Badge>}
          {expired && <Badge variant="secondary">Expired</Badge>}
          {!revoked && !expired && expiresWithin(token, EXPIRES_SOON_MS) && <Badge variant="secondary">Expires soon</Badge>}
        </p>
        <p className="text-muted-foreground text-xs">
          {token.last_used_at === null ? "Never used" : <>Last used <RelativeTime iso={token.last_used_at} /></>}, created{" "}
          <RelativeTime iso={token.created_at} />,{" "}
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

interface NewTokenDialogProps {
  open: boolean;
  description: string;
  placeholder: string;
  /** Read access is the default; a single level is not worth a question. */
  levels: readonly AccessLevel[];
  hints: Record<AccessLevel, string>;
  warnings: Record<AccessLevel, string>;
  mayNeverExpire: boolean;
  create: (name: string, expiresInDays: number | null, scope: AccessLevel) => Promise<CreatedApiToken>;
  onCreated: () => void;
  onClose: () => void;
}

export function NewTokenDialog({ open, onClose, ...form }: NewTokenDialogProps) {
  const [revealed, setRevealed] = useState(false);
  const close = () => {
    setRevealed(false);
    onClose();
  };
  return (
    <Dialog open={open} onOpenChange={(next) => !next && close()}>
      {open && (
        <DialogContent
          className="max-h-[90dvh] overflow-y-auto sm:max-w-md"
          showCloseButton={!revealed}
          onInteractOutside={(event) => revealed && event.preventDefault()}
          onEscapeKeyDown={(event) => revealed && event.preventDefault()}
        >
          <NewTokenForm {...form} onRevealed={() => setRevealed(true)} onClose={close} />
        </DialogContent>
      )}
    </Dialog>
  );
}

type NewTokenFormProps = Omit<NewTokenDialogProps, "open"> & { onRevealed: () => void };

function NewTokenForm({
  description,
  placeholder,
  levels,
  hints,
  warnings,
  mayNeverExpire,
  create,
  onCreated,
  onRevealed,
  onClose
}: NewTokenFormProps) {
  const [name, setName] = useState("");
  const [lifetime, setLifetime] = useState<string>(DEFAULT_LIFETIME);
  const [scope, setScope] = useState<AccessLevel>("read");
  const [nameError, setNameError] = useState<string | null>(null);
  const [pending, setPending] = useState(false);
  const [rawToken, setRawToken] = useState<string | null>(null);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const trimmed = name.trim();
    if (trimmed === "") {
      setNameError(`Name it for the client that will use it, such as ${placeholder}.`);
      return;
    }
    if (trimmed.length > MAX_NAME_LENGTH) {
      setNameError(`Keep the name to ${MAX_NAME_LENGTH} characters.`);
      return;
    }
    setNameError(null);
    setPending(true);
    try {
      const created = await create(trimmed, expiresInDays(lifetime), scope);
      setRawToken(created.raw_token);
      onRevealed();
      onCreated();
    } catch (caught) {
      setNameError(messageFor(caught));
    } finally {
      setPending(false);
    }
  };

  if (rawToken !== null) {
    return (
      <>
        <DialogHeader>
          <DialogTitle>Copy your token</DialogTitle>
          <DialogDescription>It is shown only once. Copy it before you close this window.</DialogDescription>
        </DialogHeader>
        <RevealedApiToken rawToken={rawToken} warning={warnings[scope]} />
        <DialogFooter>
          <Button type="button" onClick={onClose}>
            <Check aria-hidden="true" />
            I have stored it
          </Button>
        </DialogFooter>
      </>
    );
  }

  return (
    <>
      <DialogHeader>
        <DialogTitle>New API token</DialogTitle>
        <DialogDescription>{description}</DialogDescription>
      </DialogHeader>
      <form onSubmit={(event) => void submit(event)} noValidate className="space-y-4">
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
            placeholder={placeholder}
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
              {LIFETIMES.filter((option) => mayNeverExpire || option.value !== NO_EXPIRY).map((option) => (
                <SelectItem key={option.value} value={option.value}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        {levels.length > 1 && (
          <div className="space-y-2">
            <Label htmlFor="api-token-scope">Access</Label>
            <AccessSelect
              id="api-token-scope"
              value={scope}
              levels={levels}
              describedBy="api-token-scope-hint"
              onChange={setScope}
            />
            <p id="api-token-scope-hint" className="text-muted-foreground text-xs">
              {hints[scope]}
            </p>
          </div>
        )}
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" disabled={pending}>
            Create token
          </Button>
        </DialogFooter>
      </form>
    </>
  );
}

interface RevokeTokenDialogProps {
  /** The token awaiting confirmation, or null when the dialog is closed. */
  target: ApiToken | null;
  pending: boolean;
  onRevoke: (token: ApiToken) => void;
  onClose: () => void;
}

export function RevokeTokenDialog({ target, pending, onRevoke, onClose }: RevokeTokenDialogProps) {
  return (
    <Dialog open={target !== null} onOpenChange={(open) => !open && onClose()}>
      {target !== null && (
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Revoke {target.name}?</DialogTitle>
            <DialogDescription>
              Clients using this token stop working at once. Revoking cannot be undone.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button type="button" variant="destructive" disabled={pending} onClick={() => onRevoke(target)}>
              Revoke token
            </Button>
          </DialogFooter>
        </DialogContent>
      )}
    </Dialog>
  );
}
