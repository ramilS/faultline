import { Check, Copy, ShieldCheck, TriangleAlert } from "lucide-react";
import { useCallback, useState, type FormEvent, type ReactNode } from "react";
import { toast } from "sonner";

import { ApiError, type MfaSetup, type MfaStatus } from "@/api";
import { api } from "@/apiClient";
import { ErrorState } from "@/components/ErrorState";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { QrCode } from "@/features/account/QrCode";
import { messageFor } from "@/errors";
import { useAsyncResource } from "@/hooks/useAsyncResource";
import { copyToClipboard } from "@/lib/clipboard";

type Mode =
  | { readonly kind: "idle" }
  | { readonly kind: "password" }
  | { readonly kind: "scan"; readonly setup: MfaSetup }
  | { readonly kind: "codes"; readonly codes: readonly string[] }
  | { readonly kind: "regenerate" }
  | { readonly kind: "disable" };

export function twoFactorErrorMessage(caught: unknown): string {
  if (caught instanceof ApiError && caught.status === 429) {
    const wait = caught.retryAfterSeconds;
    return wait === null
      ? "Too many attempts. Wait a moment and try again."
      : `Too many attempts. Try again in ${wait} second${wait === 1 ? "" : "s"}.`;
  }
  return messageFor(caught);
}

function RecoveryCodes({ codes, onDone }: { codes: readonly string[]; onDone: () => void }) {
  const text = codes.join("\n");
  return (
    <Alert className="border-level-warning/40 bg-level-warning-surface">
      <TriangleAlert className="text-level-warning" aria-hidden="true" />
      <AlertTitle>Save your recovery codes</AlertTitle>
      <AlertDescription>
        <p>
          Each code signs you in once if you lose your authenticator. They are shown only now; store them somewhere
          safe, such as a password manager.
        </p>
        <ul aria-label="Recovery codes" className="bg-muted mt-3 grid w-full grid-cols-2 gap-1 rounded-md p-3 font-mono text-sm select-all">
          {codes.map((code) => (
            <li key={code}>{code}</li>
          ))}
        </ul>
        <div className="mt-3 flex gap-2">
          <Button type="button" variant="outline" size="sm" onClick={() => void copyToClipboard(text, "Recovery codes")}>
            <Copy aria-hidden="true" />
            Copy
          </Button>
          <Button type="button" variant="ghost" size="sm" onClick={onDone}>
            <Check aria-hidden="true" />
            I have stored them
          </Button>
        </div>
      </AlertDescription>
    </Alert>
  );
}

interface FieldProps {
  id: string;
  label: string;
  value: string;
  onChange: (value: string) => void;
  kind: "password" | "code";
  autoFocus?: boolean;
}

function Field({ id, label, value, onChange, kind, autoFocus }: FieldProps) {
  return (
    <div className="space-y-2">
      <Label htmlFor={id}>{label}</Label>
      <Input
        id={id}
        type={kind === "password" ? "password" : "text"}
        autoComplete={kind === "password" ? "current-password" : "one-time-code"}
        inputMode={kind === "code" ? "numeric" : undefined}
        className={kind === "code" ? "font-mono" : undefined}
        value={value}
        onChange={(event) => onChange(event.target.value)}
        autoFocus={autoFocus}
      />
    </div>
  );
}

interface StepFormProps {
  submitLabel: string;
  busyLabel: string;
  destructive?: boolean;
  canSubmit: boolean;
  onSubmit: () => Promise<void>;
  onCancel: () => void;
  children: ReactNode;
}

function StepForm({ submitLabel, busyLabel, destructive, canSubmit, onSubmit, onCancel, children }: StepFormProps) {
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      await onSubmit();
    } catch (caught) {
      setError(twoFactorErrorMessage(caught));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <form className="max-w-sm space-y-4" onSubmit={(event) => void submit(event)} noValidate>
      {children}
      {error !== null && (
        <p role="alert" className="text-destructive text-sm">
          {error}
        </p>
      )}
      <div className="flex gap-2">
        <Button type="submit" variant={destructive ? "destructive" : "default"} disabled={submitting || !canSubmit}>
          {submitting ? busyLabel : submitLabel}
        </Button>
        <Button type="button" variant="outline" onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </form>
  );
}

export function TwoFactorSection() {
  const { state, reload } = useAsyncResource<MfaStatus>(useCallback(() => api.getMfaStatus(), []));
  const [mode, setMode] = useState<Mode>({ kind: "idle" });
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");

  const goTo = (next: Mode) => {
    setPassword("");
    setCode("");
    setMode(next);
  };
  const finish = () => {
    goTo({ kind: "idle" });
    void reload({ silent: true });
  };

  if (state.status === "loading") {
    return <Skeleton className="h-10 w-full max-w-sm" />;
  }
  if (state.status === "failed") {
    return <ErrorState message={state.message} onRetry={() => void reload()} />;
  }
  const status = state.value;

  if (!status.available) {
    return (
      <p className="text-muted-foreground text-sm">
        You sign in with single sign-on, so your identity provider handles two-factor authentication.
      </p>
    );
  }

  switch (mode.kind) {
    case "codes":
      return <RecoveryCodes codes={mode.codes} onDone={finish} />;
    case "password":
      return (
        <StepForm
          submitLabel="Continue"
          busyLabel="Checking…"
          canSubmit={password !== ""}
          onCancel={() => goTo({ kind: "idle" })}
          onSubmit={async () => goTo({ kind: "scan", setup: await api.beginMfaSetup(password) })}
        >
          <Field id="mfa-setup-password" label="Current password" kind="password" value={password} onChange={setPassword} autoFocus />
        </StepForm>
      );
    case "scan":
      return (
        <div className="space-y-4">
          <p className="text-muted-foreground text-sm">
            Scan this code with an authenticator app such as 1Password, Google Authenticator or Aegis, then enter the
            6-digit code it shows.
          </p>
          <QrCode value={mode.setup.otpauth_uri} label="Two-factor setup QR code" />
          <p className="text-muted-foreground text-xs">
            Can&apos;t scan it? Enter this key instead:{" "}
            <code aria-label="Setup key" className="bg-muted rounded px-1.5 py-0.5 font-mono break-all select-all">
              {mode.setup.secret}
            </code>
          </p>
          <StepForm
            submitLabel="Turn on"
            busyLabel="Verifying…"
            canSubmit={code.trim() !== ""}
            onCancel={() => goTo({ kind: "idle" })}
            onSubmit={async () => {
              const codes = await api.enableMfa(code.trim());
              toast.success("Two-factor authentication is on. Your other sessions were signed out.");
              goTo({ kind: "codes", codes });
            }}
          >
            <Field id="mfa-setup-code" label="Authentication code" kind="code" value={code} onChange={setCode} />
          </StepForm>
        </div>
      );
    case "regenerate":
      return (
        <StepForm
          submitLabel="Generate new codes"
          busyLabel="Generating…"
          canSubmit={code.trim() !== ""}
          onCancel={() => goTo({ kind: "idle" })}
          onSubmit={async () => goTo({ kind: "codes", codes: await api.regenerateRecoveryCodes(code.trim()) })}
        >
          <p className="text-muted-foreground text-sm">Your current recovery codes stop working.</p>
          <Field id="mfa-regenerate-code" label="Authentication code" kind="code" value={code} onChange={setCode} autoFocus />
        </StepForm>
      );
    case "disable":
      return (
        <StepForm
          submitLabel="Turn off"
          busyLabel="Turning off…"
          destructive
          canSubmit={password !== "" && code.trim() !== ""}
          onCancel={() => goTo({ kind: "idle" })}
          onSubmit={async () => {
            await api.disableMfa(password, code.trim());
            toast.success("Two-factor authentication is off.");
            finish();
          }}
        >
          <Field id="mfa-disable-password" label="Current password" kind="password" value={password} onChange={setPassword} autoFocus />
          <Field id="mfa-disable-code" label="Authentication or recovery code" kind="code" value={code} onChange={setCode} />
        </StepForm>
      );
    case "idle":
      break;
  }

  if (!status.enabled) {
    return (
      <div className="space-y-3">
        <p className="text-muted-foreground text-sm">
          Ask for a code from an authenticator app after your password. Off for your account.
        </p>
        <Button type="button" variant="outline" onClick={() => goTo({ kind: "password" })}>
          Set up two-factor authentication
        </Button>
      </div>
    );
  }

  const remaining = status.recovery_codes_remaining;
  return (
    <div className="space-y-3">
      <p className="flex items-center gap-2 text-sm">
        <ShieldCheck className="text-status-resolved size-4" aria-hidden="true" />
        On. {remaining} recovery code{remaining === 1 ? "" : "s"} left.
      </p>
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="outline" onClick={() => goTo({ kind: "regenerate" })}>
          New recovery codes
        </Button>
        <Button
          type="button"
          variant="outline"
          className="text-destructive hover:text-destructive"
          onClick={() => goTo({ kind: "disable" })}
        >
          Turn off
        </Button>
      </div>
    </div>
  );
}
