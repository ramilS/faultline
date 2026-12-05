import { AlertCircle, Eye, EyeOff, Loader2 } from "lucide-react";
import { useEffect, useState, type FormEvent } from "react";
import { Navigate, useSearchParams } from "react-router-dom";

import { ApiError, fetchAuthProviders, type AuthProviders } from "@/api";
import zitadelLogoDark from "@/assets/zitadel-logo-dark.svg";
import zitadelLogoLight from "@/assets/zitadel-logo-light.svg";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { messageFor } from "@/errors";
import { MfaStep } from "@/features/auth/MfaStep";
import { ssoProviderEntries, ssoProvidersLabel, ssoStartHref } from "@/features/auth/ssoProvider";
import { useSession } from "@/features/auth/SessionProvider";
import { ThemeToggle } from "@/features/theme/ThemeToggle";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";
import { safeNextPath } from "@/lib/nextPath";

const DEFAULT_LANDING = "/issues";

function ZitadelLogo() {
  return (
    <>
      <img src={zitadelLogoLight} alt="" aria-hidden="true" className="size-4 dark:hidden" />
      <img src={zitadelLogoDark} alt="" aria-hidden="true" className="hidden size-4 dark:block" />
    </>
  );
}

function failureMessage(caught: unknown): string {
  if (caught instanceof ApiError) {
    // Deliberately does not distinguish unknown email from wrong password.
    if (caught.status === 401) {
      return "Invalid email or password.";
    }
    if (caught.status === 429) {
      const wait = caught.retryAfterSeconds;
      return wait === null
        ? "Too many sign-in attempts. Wait a moment and try again."
        : `Too many sign-in attempts. Try again in ${wait} second${wait === 1 ? "" : "s"}.`;
    }
  }
  return messageFor(caught);
}

export function LoginPage() {
  const { session, signIn } = useSession();
  useDocumentTitle("Sign in");
  const [searchParams] = useSearchParams();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [passwordVisible, setPasswordVisible] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [providers, setProviders] = useState<AuthProviders | null>(null);
  const [step, setStep] = useState<"password" | "mfa">("password");
  const [ownerPasswordOpen, setOwnerPasswordOpen] = useState(false);

  const requestedNext = safeNextPath(searchParams.get("next"));
  const destination = requestedNext ?? DEFAULT_LANDING;

  // A failed request must leave `providers` at null rather than some partial
  // or error state: null already means "render no SSO control", which is the
  // only safe default for a deployment we couldn't ask.
  useEffect(() => {
    let active = true;
    fetchAuthProviders()
      .then((result) => {
        if (active) {
          setProviders(result);
        }
      })
      .catch(() => {
        // Swallowed deliberately: a broken /auth/providers call must not
        // block or break the password login form, it should just mean no
        // SSO control is offered.
      });
    return () => {
      active = false;
    };
  }, []);

  if (session.state === "authenticated") {
    return <Navigate to={destination} replace />;
  }

  const sso = providers?.sso;
  const ssoEntries = ssoProviderEntries(sso);
  const ssoFirst = ssoEntries.length > 0 && sso?.required_for_members === true;
  const passwordFormShown = !ssoFirst || ownerPasswordOpen || error !== null;

  const ssoButton =
    ssoEntries.length > 0 ? (
      <div className="space-y-2">
        {ssoEntries.map((entry) => (
          <Button key={entry.slug} asChild variant={ssoFirst ? "default" : "outline"} className="w-full">
            <a href={ssoStartHref(entry.slug, { next: requestedNext })}>
              {entry.slug === "zitadel" && <ZitadelLogo />}
              Sign in with {entry.name}
            </a>
          </Button>
        ))}
      </div>
    ) : null;

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setSubmitting(true);
    setError(null);
    try {
      const outcome = await signIn({ email, password });
      if (outcome === "mfa_required") {
        setPassword("");
        setStep("mfa");
      }
    } catch (caught) {
      setError(failureMessage(caught));
      setPassword("");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <main className="relative flex min-h-dvh items-center justify-center p-6">
      <div className="my-8 w-full max-w-sm">
        <div className="mb-8">
          <h1 className="text-2xl font-semibold tracking-tight">Faultline</h1>
          <p className="text-muted-foreground mt-1 text-sm">
            {step === "mfa" ? "Two-factor authentication" : "Sign in to continue."}
          </p>
        </div>

        {step === "mfa" ? (
          <MfaStep
            onExpired={(message) => {
              setStep("password");
              setError(message);
            }}
          />
        ) : ssoFirst ? (
          ssoButton
        ) : null}

        {step === "password" && ssoFirst && !passwordFormShown && (
          <button
            type="button"
            onClick={() => setOwnerPasswordOpen(true)}
            className="text-muted-foreground hover:text-foreground mt-6 w-full text-center text-xs underline underline-offset-4"
          >
            Owner? Sign in with a password
          </button>
        )}

        {step === "password" && ssoFirst && passwordFormShown && <div className="text-muted-foreground my-6 text-center text-xs">Owner sign-in</div>}

        {step === "password" && passwordFormShown && (
          <form className="space-y-4" onSubmit={submit} noValidate>
            {error !== null && (
              <Alert variant="destructive" role="alert">
                <AlertCircle className="size-4" aria-hidden="true" />
                <AlertDescription>{error}</AlertDescription>
              </Alert>
            )}

            <div className="space-y-2">
              <Label htmlFor="email">Email</Label>
              <Input
                id="email"
                name="email"
                type="email"
                autoComplete="email"
                autoFocus
                required
                value={email}
                onChange={(event) => setEmail(event.target.value)}
              />
            </div>

            <div className="space-y-2">
              <Label htmlFor="password">Password</Label>
              <div className="relative">
                <Input
                  id="password"
                  name="password"
                  type={passwordVisible ? "text" : "password"}
                  autoComplete="current-password"
                  required
                  value={password}
                  onChange={(event) => setPassword(event.target.value)}
                  className="pr-10"
                />
                <button
                  type="button"
                  onClick={() => setPasswordVisible((visible) => !visible)}
                  aria-label={passwordVisible ? "Hide password" : "Show password"}
                  aria-pressed={passwordVisible}
                  className="text-muted-foreground hover:text-foreground absolute inset-y-0 right-0 flex w-10 items-center justify-center rounded-md"
                >
                  {passwordVisible ? (
                    <EyeOff className="size-4" aria-hidden="true" />
                  ) : (
                    <Eye className="size-4" aria-hidden="true" />
                  )}
                </button>
              </div>
            </div>

            <Button type="submit" className="w-full" disabled={submitting}>
              {submitting && <Loader2 className="size-4 animate-spin" aria-hidden="true" />}
              {submitting ? "Signing in…" : "Sign in"}
            </Button>
          </form>
        )}

        {step === "password" && !ssoFirst && ssoButton !== null && (
          <>
            <div className="text-muted-foreground my-6 text-center text-xs">or</div>
            {ssoButton}
          </>
        )}

        <p className="text-muted-foreground mt-6 text-xs">
          {ssoFirst
            ? `Members sign in with ${ssoProvidersLabel(ssoEntries)}. Password sign-in is for the owner of this instance.`
            : "Faultline has no public registration. Ask an owner of this instance to create your account."}
        </p>
      </div>
      <div className="absolute top-4 right-4">
        <ThemeToggle />
      </div>
    </main>
  );
}
