import { KeyRound, Plus } from "lucide-react";
import { useCallback, useState } from "react";

import type { SsoProvider, SsoProviderList } from "@/api";
import { api } from "@/apiClient";
import { EmptyState } from "@/components/EmptyState";
import { ErrorState } from "@/components/ErrorState";
import { PageHeader } from "@/components/PageHeader";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { DeleteSsoProviderDialog } from "@/features/settings/DeleteSsoProviderDialog";
import { SsoProviderDialog } from "@/features/settings/SsoProviderDialog";
import { useAsyncResource } from "@/hooks/useAsyncResource";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";

const SSO_SETTINGS_LABEL = "Single sign-on";

export function SsoProvidersPage() {
  useDocumentTitle(SSO_SETTINGS_LABEL);
  const { state, reload } = useAsyncResource<SsoProviderList>(useCallback(() => api.listSsoProviders(), []));
  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<SsoProvider | null>(null);
  const [deleting, setDeleting] = useState<SsoProvider | null>(null);

  const openForm = (provider: SsoProvider | null) => {
    setEditing(provider);
    setFormOpen(true);
  };

  const closeForm = () => {
    setFormOpen(false);
    setEditing(null);
  };

  const saveAndClose = async () => {
    closeForm();
    await reload({ silent: true });
  };

  const callbackURL = state.status === "ready" ? state.value.callback_url : "";
  const canAdd = state.status === "ready" && callbackURL !== "";
  const addButton = (
    <Button size="sm" onClick={() => openForm(null)} disabled={!canAdd}>
      <Plus aria-hidden="true" />
      Add provider
    </Button>
  );

  return (
    <>
      <PageHeader
        title={SSO_SETTINGS_LABEL}
        description="OpenID Connect providers members can sign in with. Each one gets its own button on the sign-in page."
      >
        {addButton}
      </PageHeader>

      <div className="space-y-4 p-4 sm:p-6">
        {state.status === "loading" && <Skeleton className="h-24 w-full" />}
        {state.status === "failed" && <ErrorState message={state.message} onRetry={() => void reload()} />}

        {state.status === "ready" && (
          <div className="bg-muted/40 rounded-md border p-3 text-sm">
            {callbackURL === "" ? (
              <p>
                Set <code>FAULTLINE_PUBLIC_URL</code> (https) or <code>FAULTLINE_OIDC_REDIRECT_URL</code> to add providers
                here: each provider must redirect back to this instance.
              </p>
            ) : (
              <p className="break-all">
                Register this redirect URI with every provider: <code>{callbackURL}</code>
              </p>
            )}
          </div>
        )}

        {state.status === "ready" && state.value.providers.length === 0 && (
          <EmptyState
            icon={KeyRound}
            title="No identity providers yet"
            description="Add Google Workspace, Zitadel, Okta, Keycloak, Microsoft Entra or any other OpenID Connect provider. Access is limited to the domains or groups you allow."
            action={
              canAdd ? (
                <Button size="sm" onClick={() => openForm(null)}>
                  <Plus aria-hidden="true" />
                  Add the first provider
                </Button>
              ) : undefined
            }
          />
        )}

        {state.status === "ready" && state.value.providers.length > 0 && (
          <ul className="divide-y rounded-md border">
            {state.value.providers.map((provider) => (
              <li key={provider.slug} className="flex flex-wrap items-center justify-between gap-3 p-4">
                <div className="min-w-0 space-y-1">
                  <div className="flex items-center gap-2">
                    <span className="font-medium">{provider.name}</span>
                    <code className="text-muted-foreground text-xs">{provider.slug}</code>
                    {provider.source === "environment" && <Badge variant="secondary">Environment</Badge>}
                  </div>
                  <p className="text-muted-foreground truncate text-xs">{provider.issuer}</p>
                  <p className="text-muted-foreground text-xs">{describeAccess(provider)}</p>
                </div>
                {provider.source === "api" ? (
                  <div className="flex gap-2">
                    <Button size="sm" variant="outline" onClick={() => openForm(provider)}>
                      Edit
                    </Button>
                    <Button size="sm" variant="outline" onClick={() => setDeleting(provider)}>
                      Delete
                    </Button>
                  </div>
                ) : (
                  <p className="text-muted-foreground text-xs">Change it in the environment and restart.</p>
                )}
              </li>
            ))}
          </ul>
        )}
      </div>

      <SsoProviderDialog open={formOpen} provider={editing} onClose={closeForm} onSaved={saveAndClose} />
      <DeleteSsoProviderDialog target={deleting} onClose={() => setDeleting(null)} onDeleted={() => reload({ silent: true })} />
    </>
  );
}

function describeAccess(provider: SsoProvider): string {
  const parts: string[] = [];
  if (provider.allowed_domains.length > 0) {
    parts.push(`domains ${provider.allowed_domains.join(", ")}`);
  }
  if (provider.allowed_groups.length > 0) {
    parts.push(`groups ${provider.allowed_groups.join(", ")}`);
  }
  const access = `Allows ${parts.join(" and ")}`;
  return provider.link_by_email ? `${access}; links existing accounts by email.` : `${access}.`;
}
