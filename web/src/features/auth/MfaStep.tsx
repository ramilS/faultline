import { AlertCircle, Loader2 } from "lucide-react";
import { useState, type FormEvent } from "react";

import { ApiError } from "@/api";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { messageFor } from "@/errors";
import { useSession } from "@/features/auth/SessionProvider";

interface MfaStepProps {
  /** Called when the server no longer holds the sign-in: the password step starts over. */
  onExpired: (message: string) => void;
}

export function mfaFailureMessage(caught: unknown): string {
  if (caught instanceof ApiError) {
    if (caught.status === 401) {
      return "That code is not valid. Check the time on your device, or use a recovery code.";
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

export function MfaStep({ onExpired }: MfaStepProps) {
  const { completeMfa } = useSession();
  const [code, setCode] = useState("");
  const [useRecoveryCode, setUseRecoveryCode] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setSubmitting(true);
    setError(null);
    try {
      await completeMfa(code.trim());
    } catch (caught) {
      if (caught instanceof ApiError && caught.status === 410) {
        onExpired("Your sign-in expired. Enter your password again.");
        return;
      }
      setError(mfaFailureMessage(caught));
      setCode("");
    } finally {
      setSubmitting(false);
    }
  };

  const label = useRecoveryCode ? "Recovery code" : "Authentication code";

  return (
    <form className="space-y-4" onSubmit={submit} noValidate>
      <p className="text-muted-foreground text-sm">
        {useRecoveryCode
          ? "Enter one of the recovery codes you saved when you turned on two-factor authentication. Each code works once."
          : "Enter the 6-digit code from your authenticator app."}
      </p>

      {error !== null && (
        <Alert variant="destructive" role="alert">
          <AlertCircle className="size-4" aria-hidden="true" />
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}

      <div className="space-y-2">
        <Label htmlFor="mfa-code">{label}</Label>
        <Input
          id="mfa-code"
          name="code"
          autoComplete="one-time-code"
          inputMode={useRecoveryCode ? "text" : "numeric"}
          autoFocus
          required
          value={code}
          onChange={(event) => {
            setCode(event.target.value);
            setError(null);
          }}
          className="font-mono"
        />
      </div>

      <Button type="submit" className="w-full" disabled={submitting || code.trim() === ""}>
        {submitting && <Loader2 className="size-4 animate-spin" aria-hidden="true" />}
        {submitting ? "Verifying…" : "Verify"}
      </Button>

      <Button
        type="button"
        variant="link"
        className="w-full"
        onClick={() => {
          setUseRecoveryCode((current) => !current);
          setCode("");
          setError(null);
        }}
      >
        {useRecoveryCode ? "Use your authenticator app instead" : "Use a recovery code instead"}
      </Button>
    </form>
  );
}
