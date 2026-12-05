import { AlertCircle, Loader2 } from "lucide-react";
import { useEffect, useState, type FormEvent } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";

import { acceptInvite, ApiError, fetchAuthProviders, lookupInvite, type AuthProviders, type Invitation } from "@/api";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { messageFor } from "@/errors";
import { ssoProviderEntries, ssoStartHref } from "@/features/auth/ssoProvider";
import { useSession } from "@/features/auth/SessionProvider";
import { ThemeToggle } from "@/features/theme/ThemeToggle";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";

const MINIMUM_PASSWORD_LENGTH = 12;
const LANDING = "/issues";

type LookupState =
  | { readonly status: "loading" }
  | { readonly status: "invalid" }
  | { readonly status: "failed"; readonly message: string }
  | { readonly status: "ready"; readonly invitation: Invitation };

export function inviteFailureMessage(caught: unknown): string {
  if (caught instanceof ApiError) {
    if (caught.status === 410) {
      return "This invite link is invalid, already used, revoked or expired. Ask an owner for a new one.";
    }
    if (caught.status === 409) {
      return "An account with this email already exists. Sign in instead.";
    }
    if (caught.status === 429) {
      const wait = caught.retryAfterSeconds;
      return wait === null
        ? "Too many attempts. Wait a moment and try again."
        : `Too many attempts. Try again in ${wait} second${wait === 1 ? "" : "s"}.`;
    }
  }
  return messageFor(caught);
}

export function InvitePage() {
  useDocumentTitle("Accept invite");
  const { token = "" } = useParams();
  const navigate = useNavigate();
  const { retryProbe } = useSession();
  const [lookup, setLookup] = useState<LookupState>({ status: "loading" });
  const [providers, setProviders] = useState<AuthProviders | null>(null);
  const [name, setName] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    let active = true;
    lookupInvite(token)
      .then((invitation) => active && setLookup({ status: "ready", invitation }))
      .catch((caught: unknown) => {
        if (!active) {
          return;
        }
        setLookup(
          caught instanceof ApiError && caught.status === 410
            ? { status: "invalid" }
            : { status: "failed", message: inviteFailureMessage(caught) }
        );
      });
    fetchAuthProviders()
      .then((result) => active && setProviders(result))
      .catch(() => undefined);
    return () => {
      active = false;
    };
  }, [token]);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (name.trim() === "") {
      setError("Enter your name.");
      return;
    }
    if ([...password].length < MINIMUM_PASSWORD_LENGTH) {
      setError(`Choose a password of at least ${MINIMUM_PASSWORD_LENGTH} characters.`);
      return;
    }
    setError(null);
    setSubmitting(true);
    try {
      await acceptInvite({ token, name: name.trim(), password });
      retryProbe();
      navigate(LANDING, { replace: true });
    } catch (caught) {
      setError(inviteFailureMessage(caught));
      setSubmitting(false);
    }
  };

  const sso = providers?.sso;
  const ssoEntries = ssoProviderEntries(sso);
  const passwordOffered = sso?.required_for_members !== true;

  return (
    <main className="relative flex min-h-dvh items-center justify-center p-6">
      <div className="my-8 w-full max-w-sm">
        <div className="mb-8">
          <h1 className="text-2xl font-semibold tracking-tight">Faultline</h1>
          <p className="text-muted-foreground mt-1 text-sm">
            {lookup.status === "ready" ? `Create your account for ${lookup.invitation.email}.` : "Accept your invite."}
          </p>
        </div>

        {lookup.status === "loading" && <Loader2 className="text-muted-foreground size-5 animate-spin" aria-label="Loading" />}

        {(lookup.status === "invalid" || lookup.status === "failed") && (
          <Alert variant="destructive" role="alert">
            <AlertCircle className="size-4" aria-hidden="true" />
            <AlertDescription>
              {lookup.status === "invalid"
                ? "This invite link is invalid, already used, revoked or expired. Ask an owner for a new one."
                : lookup.message}
            </AlertDescription>
          </Alert>
        )}

        {lookup.status === "ready" && (
          <>
            {passwordOffered && (
              <form className="space-y-4" onSubmit={(event) => void submit(event)} noValidate>
                {error !== null && (
                  <Alert variant="destructive" role="alert">
                    <AlertCircle className="size-4" aria-hidden="true" />
                    <AlertDescription>{error}</AlertDescription>
                  </Alert>
                )}
                <div className="space-y-2">
                  <Label htmlFor="invite-name">Name</Label>
                  <Input
                    id="invite-name"
                    autoComplete="name"
                    autoFocus
                    value={name}
                    onChange={(event) => setName(event.target.value)}
                  />
                </div>
                <div className="space-y-2">
                  <Label htmlFor="invite-password">Password</Label>
                  <Input
                    id="invite-password"
                    type="password"
                    autoComplete="new-password"
                    value={password}
                    onChange={(event) => setPassword(event.target.value)}
                    aria-describedby="invite-password-help"
                  />
                  <p id="invite-password-help" className="text-muted-foreground text-xs">
                    At least {MINIMUM_PASSWORD_LENGTH} characters.
                  </p>
                </div>
                <Button type="submit" className="w-full" disabled={submitting}>
                  {submitting && <Loader2 className="size-4 animate-spin" aria-hidden="true" />}
                  {submitting ? "Creating account…" : "Create account"}
                </Button>
              </form>
            )}

            {ssoEntries.length > 0 && (
              <>
                {passwordOffered && <div className="text-muted-foreground my-6 text-center text-xs">or</div>}
                <div className="space-y-2">
                  {ssoEntries.map((entry) => (
                    <Button key={entry.slug} asChild variant={passwordOffered ? "outline" : "default"} className="w-full">
                      <a href={ssoStartHref(entry.slug, { invite: token })}>Continue with {entry.name}</a>
                    </Button>
                  ))}
                </div>
              </>
            )}
          </>
        )}

        <p className="text-muted-foreground mt-6 text-xs">
          Already have an account? <Link to="/login" className="underline underline-offset-4">Sign in</Link>
        </p>
      </div>
      <div className="absolute top-4 right-4">
        <ThemeToggle />
      </div>
    </main>
  );
}
