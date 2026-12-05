import { Check, Copy, TriangleAlert } from "lucide-react";
import { useCallback, useState, type FormEvent, type ReactNode } from "react";
import { toast } from "sonner";

import { ApiError, type MfaSetup, type MfaStatus } from "@/api";
import { api } from "@/apiClient";
import { ErrorState } from "@/components/ErrorState";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { ChangePasswordForm } from "@/features/account/ChangePasswordForm";
import { QrCode } from "@/features/account/QrCode";
import { SettingRow } from "@/features/account/SettingsCard";
import { messageFor } from "@/errors";
import { useAsyncResource } from "@/hooks/useAsyncResource";
import { copyToClipboard } from "@/lib/clipboard";

type Mode =
  | { readonly kind: "idle" }
  | { readonly kind: "change-password" }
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
          They are shown only now. Store them somewhere safe, such as a password manager.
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
    <form className="space-y-4" onSubmit={(event) => void submit(event)} noValidate>
      {children}
      {error !== null && (
        <p role="alert" className="text-destructive text-sm">
          {error}
        </p>
      )}
      <div className="flex justify-end gap-2">
        <Button type="button" variant="outline" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" variant={destructive ? "destructive" : "default"} disabled={submitting || !canSubmit}>
          {submitting ? busyLabel : submitLabel}
        </Button>
      </div>
    </form>
  );
}

interface DialogCopy {
  title: string;
  description: string;
}

const DIALOG_COPY: Record<Exclude<Mode["kind"], "idle">, DialogCopy> = {
  "change-password": {
    title: "Change password",
    description: "Changing your password signs you out everywhere else. This session stays open."
  },
  password: {
    title: "Set up two-factor authentication",
    description: "Confirm your current password to start."
  },
  scan: {
    title: "Set up two-factor authentication",
    description: "Scan the code with an authenticator app such as 1Password, Google Authenticator or Aegis."
  },
  codes: {
    title: "Recovery codes",
    description: "Each code signs you in once if you lose your authenticator app."
  },
  regenerate: {
    title: "New recovery codes",
    description: "Your current recovery codes stop working."
  },
  disable: {
    title: "Turn off two-factor authentication",
    description: "Sign-in will ask only for your password."
  }
};

export function SignInSection() {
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
    return <Skeleton className="h-24 w-full" />;
  }
  if (state.status === "failed") {
    return <ErrorState message={state.message} onRetry={() => void reload()} />;
  }
  const status = state.value;

  if (!status.available) {
    return (
      <SettingRow
        title="Single sign-on"
        description="You sign in through your identity provider. It handles your password and two-factor authentication."
      />
    );
  }

  const dialogBody = (): ReactNode => {
    switch (mode.kind) {
      case "idle":
        return null;
      case "change-password":
        return <ChangePasswordForm onDone={() => goTo({ kind: "idle" })} />;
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
            <div className="flex justify-center">
              <QrCode value={mode.setup.otpauth_uri} label="Two-factor setup QR code" />
            </div>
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
              <Field id="mfa-setup-code" label="6-digit code from the app" kind="code" value={code} onChange={setCode} />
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
    }
  };

  const closeDialog = () => (mode.kind === "codes" ? finish() : goTo({ kind: "idle" }));
  const copy = mode.kind === "idle" ? null : DIALOG_COPY[mode.kind];
  const remaining = status.recovery_codes_remaining;

  return (
    <>
      <div className="divide-border divide-y">
        <SettingRow
          title="Password"
          description="Changing it signs you out everywhere else."
          actions={
            <Button type="button" variant="outline" size="sm" onClick={() => goTo({ kind: "change-password" })}>
              Change password
            </Button>
          }
        />
        <SettingRow
          title="Two-factor authentication"
          status={
            status.enabled ? (
              <Badge variant="secondary" className="text-status-resolved">
                On
              </Badge>
            ) : (
              <Badge variant="outline">Off</Badge>
            )
          }
          description={
            status.enabled
              ? `A code from your authenticator app is asked after your password. ${remaining} recovery code${remaining === 1 ? "" : "s"} left.`
              : "Ask for a code from an authenticator app after your password."
          }
          actions={
            status.enabled ? (
              <>
                <Button type="button" variant="outline" size="sm" onClick={() => goTo({ kind: "regenerate" })}>
                  New recovery codes
                </Button>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="text-destructive hover:text-destructive"
                  onClick={() => goTo({ kind: "disable" })}
                >
                  Turn off
                </Button>
              </>
            ) : (
              <Button type="button" size="sm" onClick={() => goTo({ kind: "password" })}>
                Set up
              </Button>
            )
          }
        />
      </div>

      <Dialog open={copy !== null} onOpenChange={(open) => !open && closeDialog()}>
        {copy !== null && (
          <DialogContent
            className="max-h-[90dvh] overflow-y-auto sm:max-w-md"
            showCloseButton={mode.kind !== "codes"}
            onInteractOutside={(event) => mode.kind === "codes" && event.preventDefault()}
            onEscapeKeyDown={(event) => mode.kind === "codes" && event.preventDefault()}
          >
            <DialogHeader>
              <DialogTitle>{copy.title}</DialogTitle>
              <DialogDescription>{copy.description}</DialogDescription>
            </DialogHeader>
            {dialogBody()}
          </DialogContent>
        )}
      </Dialog>
    </>
  );
}
