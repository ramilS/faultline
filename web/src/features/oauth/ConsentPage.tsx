import { AlertCircle, Loader2, TriangleAlert } from "lucide-react";
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { Navigate, useLocation, useNavigate, useSearchParams } from "react-router-dom";

import { ApiError, startOAuthRequest, type AccessLevel, type OAuthConsent, type OAuthRequestState } from "@/api";
import { api } from "@/apiClient";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { messageFor } from "@/errors";
import { AccessSelect } from "@/features/assistants/AccessSelect";
import { grantableAccess } from "@/features/assistants/accessLevel";
import { useSession } from "@/features/auth/SessionProvider";
import { ThemeToggle } from "@/features/theme/ThemeToggle";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";

type View =
  | { kind: "loading" }
  | { kind: "consent"; consent: OAuthConsent }
  | { kind: "redirecting" }
  | { kind: "problem"; title: string; message: string };

const NOT_ENABLED: View = {
  kind: "problem",
  title: "Connecting apps is not enabled",
  message:
    "This Faultline server does not offer OAuth sign-in for MCP clients. Ask an owner to set an https FAULTLINE_PUBLIC_URL, or connect with a personal API token instead."
};

const EXPIRED: View = {
  kind: "problem",
  title: "This request has expired",
  message: "Authorization requests last ten minutes and can be used once. Start the connection again from your app."
};

const NOT_ENABLED_MESSAGE = "mcp oauth is not enabled on this server";

function failureView(caught: unknown): View {
  if (caught instanceof ApiError && caught.status === 404) {
    return caught.message === NOT_ENABLED_MESSAGE ? NOT_ENABLED : EXPIRED;
  }
  return { kind: "problem", title: "Something went wrong", message: messageFor(caught) };
}

function consentPath(rid: string): string {
  return `/oauth/authorize?rid=${encodeURIComponent(rid)}`;
}

export function ConsentPage() {
  useDocumentTitle("Connect an app");
  const { session } = useSession();
  const location = useLocation();
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const rid = searchParams.get("rid");
  const [view, setView] = useState<View>({ kind: "loading" });
  const [pending, setPending] = useState(false);
  const [refused, setRefused] = useState<string | null>(null);
  const started = useRef(false);

  const show = useCallback((state: OAuthRequestState) => {
    if (state.redirect !== undefined) {
      setView({ kind: "redirecting" });
      window.location.assign(state.redirect);
    } else if (state.refusal !== undefined) {
      setView({ kind: "problem", title: "This app cannot be connected", message: state.refusal.message });
    } else if (state.consent !== undefined) {
      setView({ kind: "consent", consent: state.consent });
    }
  }, []);

  useEffect(() => {
    if (rid !== null || started.current) {
      return;
    }
    started.current = true;
    const query = location.search.replace(/^\?/, "");
    if (query === "") {
      setView({
        kind: "problem",
        title: "Nothing to authorize",
        message: "This link carries no authorization request. Start the connection again from your app."
      });
      return;
    }
    startOAuthRequest(query)
      .then((id) => navigate(consentPath(id), { replace: true }))
      .catch((caught: unknown) => {
        setView(caught instanceof ApiError && caught.status === 404 ? NOT_ENABLED : failureView(caught));
      });
  }, [rid, location.search, navigate]);

  const authenticated = session.state === "authenticated";
  useEffect(() => {
    if (rid === null || !authenticated) {
      return;
    }
    let active = true;
    setView({ kind: "loading" });
    api
      .describeOAuthRequest(rid)
      .then((state) => active && show(state))
      .catch((caught: unknown) => active && setView(failureView(caught)));
    return () => {
      active = false;
    };
  }, [rid, authenticated, show]);

  if (rid !== null && session.state === "anonymous") {
    return <Navigate to={`/login?next=${encodeURIComponent(consentPath(rid))}`} replace />;
  }

  const decide = async (approve: boolean, access: AccessLevel) => {
    if (rid === null) {
      return;
    }
    setPending(true);
    setRefused(null);
    try {
      show(await api.decideOAuthRequest(rid, approve, access));
    } catch (caught) {
      if (caught instanceof ApiError && caught.status === 403) {
        setRefused(messageFor(caught));
      } else {
        setView(failureView(caught));
      }
    } finally {
      setPending(false);
    }
  };

  let content: ReactNode;
  if (session.state === "unavailable" && rid !== null) {
    content = <Problem title="Faultline is unreachable" message={session.message} />;
  } else if (view.kind === "problem") {
    content = <Problem title={view.title} message={view.message} />;
  } else if (view.kind === "consent" && session.state === "authenticated") {
    content = (
      <ConsentDetails
        consent={view.consent}
        email={session.user.email}
        isOwner={session.user.role === "owner"}
        pending={pending}
        refused={refused}
        onDecide={(approve, access) => void decide(approve, access)}
      />
    );
  } else {
    content = (
      <div className="flex justify-center py-10" role="status" aria-live="polite">
        <Loader2 className="text-muted-foreground size-5 animate-spin" aria-hidden="true" />
        <span className="sr-only">{view.kind === "redirecting" ? "Returning to the app…" : "Loading…"}</span>
      </div>
    );
  }

  return (
    <main className="relative flex min-h-dvh items-center justify-center p-6">
      <div className="my-8 w-full max-w-md">{content}</div>
      <div className="absolute top-4 right-4">
        <ThemeToggle />
      </div>
    </main>
  );
}

function Problem({ title, message }: { title: string; message: string }) {
  return (
    <Alert variant="destructive" role="alert">
      <AlertCircle className="size-4" aria-hidden="true" />
      <AlertTitle>{title}</AlertTitle>
      <AlertDescription>{message}</AlertDescription>
    </Alert>
  );
}

interface ConsentDetailsProps {
  consent: OAuthConsent;
  email: string;
  isOwner: boolean;
  pending: boolean;
  refused: string | null;
  onDecide: (approve: boolean, access: AccessLevel) => void;
}

function accessHint(access: AccessLevel, requestedWrite: boolean): string {
  if (access === "admin") {
    return "Choose Read only or Read and write instead if the app needs to work with issues.";
  }
  return requestedWrite
    ? "The app asks to resolve, ignore, reopen and assign issues. Choose Read only to keep it from changing them."
    : "The app did not ask to change issues. Give it more access only if you need it to.";
}

function ConsentDetails({ consent, email, isOwner, pending, refused, onDecide }: ConsentDetailsProps) {
  const [access, setAccess] = useState<AccessLevel>(consent.requested_write ? "read_write" : "read");
  const user = <span className="font-medium">{email}</span>;
  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-xl font-semibold tracking-tight break-words">Connect {consent.client_name} to Faultline?</h1>
        <p className="text-muted-foreground mt-2 text-sm">
          {access === "admin" ? (
            <>It will have admin access to every project, as {user}. It cannot read issues or events.</>
          ) : (
            <>
              It will read the issues and events of every project you can read, as {user}.
              {access === "read_write"
                ? " It can also resolve, ignore, reopen and assign their issues."
                : " It cannot change anything."}
            </>
          )}
        </p>
      </div>

      <div className="space-y-2">
        <Label htmlFor="oauth-consent-access">Access</Label>
        <AccessSelect
          id="oauth-consent-access"
          value={access}
          levels={grantableAccess(isOwner)}
          describedBy="oauth-consent-access-hint"
          onChange={setAccess}
        />
        <p id="oauth-consent-access-hint" className="text-muted-foreground text-xs">
          {accessHint(access, consent.requested_write)}
        </p>
      </div>

      <dl className="space-y-2 text-sm">
        <div className="flex justify-between gap-4">
          <dt className="text-muted-foreground">App</dt>
          <dd className="flex items-center gap-2 text-right">
            {consent.client_host !== null ? (
              <span className="font-mono break-all">{consent.client_host}</span>
            ) : (
              <Badge variant="secondary">Unverified</Badge>
            )}
          </dd>
        </div>
        <div className="flex justify-between gap-4">
          <dt className="text-muted-foreground">Returns to</dt>
          <dd className="font-mono break-all">{consent.redirect_host}</dd>
        </div>
      </dl>

      {!consent.verified && (
        <p className="text-muted-foreground text-xs">
          The app registered itself, so Faultline cannot confirm who publishes it. Approve only if you just started this
          connection.
        </p>
      )}
      {consent.redirect_host_differs && (
        <Warning title="Different return address">
          The app is published by {consent.client_host} but sends you back to {consent.redirect_host}. Approve only if you
          expect that.
        </Warning>
      )}
      {consent.loopback_redirect && (
        <Warning title="An app on this computer">
          Access goes to a program running on this device. Approve only if you started the connection here, for example
          from a terminal or an editor.
        </Warning>
      )}

      {refused !== null && <Problem title="Access not granted" message={refused} />}

      <div className="flex justify-end gap-2">
        <Button type="button" variant="outline" disabled={pending} onClick={() => onDecide(false, access)}>
          Deny
        </Button>
        <Button type="button" disabled={pending} onClick={() => onDecide(true, access)}>
          Approve
        </Button>
      </div>
    </div>
  );
}

function Warning({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Alert className="border-level-warning/40 bg-level-warning-surface">
      <TriangleAlert className="text-level-warning" aria-hidden="true" />
      <AlertTitle>{title}</AlertTitle>
      <AlertDescription>{children}</AlertDescription>
    </Alert>
  );
}
