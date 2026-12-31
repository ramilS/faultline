import { useState, type FormEvent } from "react";

import type { Project } from "@/api";
import { api } from "@/apiClient";
import { SettingsCard } from "@/components/SettingsCard";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { useSaveForm } from "@/hooks/useSaveForm";

interface AllowedDomainsFormProps {
  project: Project;
  editable: boolean;
  onSaved: () => Promise<void>;
}

function domainLines(text: string): string[] {
  return text
    .split(/[\s,]+/)
    .map((line) => line.trim())
    .filter((line) => line !== "");
}

export function AllowedDomainsForm({ project, editable, onSaved }: AllowedDomainsFormProps) {
  const [text, setText] = useState(project.allowed_domains.join("\n"));
  const { submitting, error, saved, touch, submit: save } = useSaveForm();

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    await save(async () => {
      const updated = await api.updateAllowedDomains(project.slug, domainLines(text));
      setText(updated.allowed_domains.join("\n"));
      await onSaved();
    });
  };

  return (
    <SettingsCard
      id="allowed-domains-card"
      title="Allowed domains"
      description={
        <>
            Browser pages on other sites cannot send events with this project's DSN. Requests without an Origin or
            Referer header, such as those from server SDKs, are always accepted.
        </>
      }
    >
      <form onSubmit={(event) => void submit(event)} className="space-y-4">
        <div className="space-y-2">
          <Label htmlFor="allowed-domains">Domains</Label>
          <textarea
            id="allowed-domains"
            value={text}
            disabled={!editable}
            rows={4}
            placeholder={"app.example.com\n*.example.com"}
            aria-describedby="allowed-domains-hint"
            onChange={(event) => {
              setText(event.target.value);
              touch();
            }}
            className="border-input bg-background focus-visible:ring-ring/50 w-full rounded-md border px-3 py-2 font-mono text-sm shadow-xs outline-none focus-visible:ring-[3px] disabled:cursor-not-allowed disabled:opacity-50"
          />
          <p id="allowed-domains-hint" className="text-muted-foreground text-sm">
            One host per line; the port is ignored. <code>*.example.com</code> allows every subdomain of example.com but
            not example.com itself. Leave empty to accept events from any site.
          </p>
        </div>
        {error !== null && (
          <p role="alert" className="text-destructive text-sm">
            {error}
          </p>
        )}
        {saved && (
          <p role="status" className="text-sm">
            Saved.
          </p>
        )}
        {editable && (
          <Button type="submit" variant="outline" disabled={submitting}>
            {submitting ? "Saving…" : "Save allowed domains"}
          </Button>
        )}
      </form>
    </SettingsCard>
  );
}
