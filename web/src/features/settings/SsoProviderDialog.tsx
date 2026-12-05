import { useState, type FormEvent } from "react";

import type { SsoClaimMapping, SsoProvider } from "@/api";
import { api } from "@/apiClient";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { messageFor } from "@/errors";
import { CheckboxField } from "@/features/settings/CheckboxField";
import {
  draftFromProvider,
  presetDraft,
  ssoProviderDraftError,
  toSsoProviderInput,
  type SsoPreset,
  type SsoProviderDraft
} from "@/features/settings/ssoProviderForm";

interface SsoProviderDialogProps {
  open: boolean;
  /** null adds a provider; a provider edits it. */
  provider: SsoProvider | null;
  onClose: () => void;
  onSaved: () => Promise<void>;
}

export function SsoProviderDialog({ open, provider, onClose, onSaved }: SsoProviderDialogProps) {
  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) {
          onClose();
        }
      }}
    >
      {open && (
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>{provider === null ? "Add identity provider" : `Edit ${provider.name}`}</DialogTitle>
            <DialogDescription>
              Faultline checks the issuer's OpenID Connect discovery before saving.
            </DialogDescription>
          </DialogHeader>
          <SsoProviderForm key={provider?.slug ?? "new"} provider={provider} onSaved={onSaved} onCancel={onClose} />
        </DialogContent>
      )}
    </Dialog>
  );
}

const PRESETS: { value: SsoPreset; label: string }[] = [
  { value: "generic", label: "OpenID Connect" },
  { value: "google", label: "Google Workspace" },
  { value: "zitadel", label: "Zitadel" }
];

const CLAIM_FIELDS: { key: keyof SsoClaimMapping; label: string; placeholder: string }[] = [
  { key: "email", label: "Email claim", placeholder: "email" },
  { key: "email_verified", label: "Email verified claim", placeholder: "email_verified" },
  { key: "name", label: "Name claim", placeholder: "name" },
  { key: "domain", label: "Domain claim", placeholder: "domain of the email" },
  { key: "groups", label: "Groups claim", placeholder: "groups" }
];

interface SsoProviderFormProps {
  provider: SsoProvider | null;
  onSaved: () => Promise<void>;
  onCancel: () => void;
}

function SsoProviderForm({ provider, onSaved, onCancel }: SsoProviderFormProps) {
  const editing = provider !== null;
  const [preset, setPreset] = useState<SsoPreset>("generic");
  const [draft, setDraft] = useState<SsoProviderDraft>(() => (provider === null ? presetDraft("generic") : draftFromProvider(provider)));
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const edit = (change: Partial<SsoProviderDraft>) => {
    setDraft((current) => ({ ...current, ...change }));
    setError(null);
  };

  const choosePreset = (next: SsoPreset) => {
    const prefilled = presetDraft(next);
    setPreset(next);
    setDraft((current) => ({ ...prefilled, clientId: current.clientId, clientSecret: current.clientSecret }));
    setError(null);
  };

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const invalid = ssoProviderDraftError(draft, editing);
    if (invalid !== null) {
      setError(invalid);
      return;
    }
    setSubmitting(true);
    try {
      const input = toSsoProviderInput(draft);
      if (provider === null) {
        await api.createSsoProvider(input);
      } else {
        await api.updateSsoProvider(provider.slug, input);
      }
      await onSaved();
    } catch (caught) {
      setError(messageFor(caught));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <form className="space-y-4" onSubmit={(event) => void submit(event)} noValidate>
      {!editing && (
        <div className="flex flex-wrap gap-2" role="group" aria-label="Provider type">
          {PRESETS.map((option) => (
            <Button
              key={option.value}
              type="button"
              size="sm"
              variant={preset === option.value ? "default" : "outline"}
              aria-pressed={preset === option.value}
              onClick={() => choosePreset(option.value)}
            >
              {option.label}
            </Button>
          ))}
        </div>
      )}

      <div className="grid gap-4 sm:grid-cols-2">
        <TextField id="sso-name" label="Button name" value={draft.name} onChange={(name) => edit({ name })} />
        <TextField
          id="sso-slug"
          label="Slug"
          value={draft.slug}
          disabled={editing}
          help="Identifies linked accounts; it cannot change."
          onChange={(slug) => edit({ slug })}
        />
      </div>
      <TextField
        id="sso-issuer"
        label="Issuer URL"
        value={draft.issuer}
        disabled={editing}
        placeholder="https://auth.example.com"
        help={editing ? "Linked accounts belong to this issuer: delete the provider and add it again to change it." : undefined}
        onChange={(issuer) => edit({ issuer })}
      />
      <div className="grid gap-4 sm:grid-cols-2">
        <TextField id="sso-client-id" label="Client id" value={draft.clientId} onChange={(clientId) => edit({ clientId })} />
        <TextField
          id="sso-client-secret"
          label="Client secret"
          type="password"
          autoComplete="new-password"
          value={draft.clientSecret}
          placeholder={editing ? "Unchanged" : undefined}
          onChange={(clientSecret) => edit({ clientSecret })}
        />
      </div>
      <TextField
        id="sso-domains"
        label="Allowed domains"
        value={draft.allowedDomains}
        placeholder="example.com, example.org"
        help="Comma-separated, matched exactly against the domain claim, or the verified email's domain when no domain claim is set."
        onChange={(allowedDomains) => edit({ allowedDomains })}
      />
      <TextField
        id="sso-groups"
        label="Allowed groups"
        value={draft.allowedGroups}
        help="Comma-separated, matched exactly against the groups claim. With both lists set, an account needs both."
        onChange={(allowedGroups) => edit({ allowedGroups })}
      />

      <details className="space-y-4 rounded-md border p-3">
        <summary className="cursor-pointer text-sm font-medium">Scopes and claims</summary>
        <div className="mt-4 space-y-4">
          <TextField
            id="sso-scopes"
            label="Extra scopes"
            value={draft.scopes}
            help="Requested besides openid, email and profile, separated by spaces."
            onChange={(scopes) => edit({ scopes })}
          />
          <div className="grid gap-4 sm:grid-cols-2">
            {CLAIM_FIELDS.map((field) => (
              <TextField
                key={field.key}
                id={`sso-claim-${field.key}`}
                label={field.label}
                value={draft.claims[field.key]}
                placeholder={field.placeholder}
                onChange={(value) => edit({ claims: { ...draft.claims, [field.key]: value } })}
              />
            ))}
          </div>
          <CheckboxField
            id="sso-userinfo"
            label="Read claims from the userinfo endpoint"
            checked={draft.useUserInfo}
            onChange={(useUserInfo) => edit({ useUserInfo })}
          />
        </div>
      </details>

      <div className="space-y-1">
        <CheckboxField
          id="sso-link-by-email"
          label="Link existing member accounts by email"
          checked={draft.linkByEmail}
          onChange={(linkByEmail) => edit({ linkByEmail })}
        />
        <p className="text-muted-foreground pl-6 text-xs">
          Turn on only if this provider is trusted for every address it can verify: whoever it vouches for gets that
          member's account. Owner accounts are never linked. Off, a first sign-in with an address already in use is refused.
        </p>
      </div>

      {error !== null && (
        <p role="alert" className="text-destructive text-sm">
          {error}
        </p>
      )}

      <DialogFooter>
        <Button type="button" variant="outline" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" disabled={submitting}>
          {submitting ? "Checking the issuer…" : editing ? "Save" : "Add provider"}
        </Button>
      </DialogFooter>
    </form>
  );
}

interface TextFieldProps {
  id: string;
  label: string;
  value: string;
  onChange: (value: string) => void;
  type?: "text" | "password";
  autoComplete?: string;
  placeholder?: string;
  help?: string;
  disabled?: boolean;
}

function TextField({ id, label, value, onChange, type = "text", autoComplete = "off", placeholder, help, disabled }: TextFieldProps) {
  return (
    <div className="space-y-2">
      <Label htmlFor={id}>{label}</Label>
      <Input
        id={id}
        type={type}
        autoComplete={autoComplete}
        value={value}
        placeholder={placeholder}
        disabled={disabled}
        aria-describedby={help === undefined ? undefined : `${id}-help`}
        onChange={(event) => onChange(event.target.value)}
      />
      {help !== undefined && (
        <p id={`${id}-help`} className="text-muted-foreground text-xs">
          {help}
        </p>
      )}
    </div>
  );
}
