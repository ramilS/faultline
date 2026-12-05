import { useEffect, useState } from "react";
import { useSearchParams } from "react-router-dom";

import { fetchAuthProviders } from "@/api";

import { PageHeader } from "@/components/PageHeader";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { ApiTokensSection } from "@/features/account/ApiTokensSection";
import { ConnectAssistant } from "@/features/account/ConnectAssistant";
import { ConnectedAppsSection } from "@/features/account/ConnectedAppsSection";
import { ChangePasswordForm } from "@/features/account/ChangePasswordForm";
import { SessionsSection } from "@/features/account/SessionsSection";
import { TelegramSection } from "@/features/account/TelegramSection";
import { TwoFactorSection } from "@/features/account/TwoFactorSection";
import { useSession } from "@/features/auth/SessionProvider";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";

const MEMBER_ROLE_EXPLANATION =
  "Members can read and triage. Ingest keys, grouping rules and users are managed by an owner.";

const ACCOUNT_TABS = ["profile", "sessions", "api"] as const;
type AccountTab = (typeof ACCOUNT_TABS)[number];

function isAccountTab(value: string | null): value is AccountTab {
  return ACCOUNT_TABS.some((tab) => tab === value);
}

function useMcpOAuthEnabled(): boolean {
  const [enabled, setEnabled] = useState(false);
  useEffect(() => {
    let active = true;
    fetchAuthProviders()
      .then((providers) => active && setEnabled(providers.mcp_oauth?.enabled === true))
      .catch(() => active && setEnabled(false));
    return () => {
      active = false;
    };
  }, []);
  return enabled;
}

export function AccountPage() {
  const { session } = useSession();
  useDocumentTitle("Account");
  const [searchParams, setSearchParams] = useSearchParams();
  const requestedTab = searchParams.get("tab");
  const activeTab: AccountTab = isAccountTab(requestedTab) ? requestedTab : "profile";
  const oauthEnabled = useMcpOAuthEnabled();

  if (session.state !== "authenticated") {
    // AccountPage only ever renders inside RequireSession, so this is
    // unreachable in practice; it keeps the type honest without a cast.
    return null;
  }

  const { user } = session;

  const selectTab = (tab: string) => {
    setSearchParams(tab === "profile" ? {} : { tab }, { replace: true });
  };

  return (
    <>
      <PageHeader
        title="Account"
        description={user.role === "member" ? MEMBER_ROLE_EXPLANATION : undefined}
      />

      <Tabs value={activeTab} onValueChange={selectTab} className="max-w-2xl gap-6 p-4 sm:p-6">
        <TabsList>
          <TabsTrigger value="profile">Profile</TabsTrigger>
          <TabsTrigger value="sessions">Sessions</TabsTrigger>
          <TabsTrigger value="api">API access</TabsTrigger>
        </TabsList>

        <TabsContent value="profile" className="space-y-8">
          <section className="space-y-3" aria-labelledby="account-details-heading">
            <h2 id="account-details-heading" className="text-sm font-medium">
              Your details
            </h2>
            <dl className="max-w-sm space-y-2 text-sm">
              <div className="flex justify-between gap-4">
                <dt className="text-muted-foreground">Name</dt>
                <dd className="text-right">{user.name}</dd>
              </div>
              <div className="flex justify-between gap-4">
                <dt className="text-muted-foreground">Email</dt>
                <dd className="text-right font-mono break-all">{user.email}</dd>
              </div>
              <div className="flex justify-between gap-4">
                <dt className="text-muted-foreground">Role</dt>
                <dd className="text-right capitalize">{user.role}</dd>
              </div>
            </dl>
          </section>

          <section className="space-y-3" aria-labelledby="telegram-heading">
            <h2 id="telegram-heading" className="text-sm font-medium">
              Telegram
            </h2>
            <TelegramSection />
          </section>

          <section className="space-y-3" aria-labelledby="change-password-heading">
            <h2 id="change-password-heading" className="text-sm font-medium">
              Change password
            </h2>
            <p className="text-muted-foreground text-sm">
              Changing your password signs you out everywhere else. This session stays open.
            </p>
            <ChangePasswordForm />
          </section>

          <section className="space-y-3" aria-labelledby="two-factor-heading">
            <h2 id="two-factor-heading" className="text-sm font-medium">
              Two-factor authentication
            </h2>
            <TwoFactorSection />
          </section>
        </TabsContent>

        <TabsContent value="sessions">
          <section className="space-y-3" aria-labelledby="sessions-heading">
            <h2 id="sessions-heading" className="text-sm font-medium">
              Sessions
            </h2>
            <p className="text-muted-foreground text-sm">
              Every browser signed in to your account. Signing one out ends it on its next request.
            </p>
            <SessionsSection />
          </section>
        </TabsContent>

        <TabsContent value="api" className="space-y-8">
          <section className="space-y-3" aria-labelledby="api-tokens-heading">
            <h2 id="api-tokens-heading" className="text-sm font-medium">
              API tokens
            </h2>
            <p className="text-muted-foreground text-sm">
              Tokens let AI assistants and scripts read issues as you, through the MCP endpoint. They see exactly the
              projects you see.
            </p>
            <ApiTokensSection oauthEnabled={oauthEnabled} />
          </section>

          {oauthEnabled && (
            <section className="space-y-3" aria-labelledby="connected-apps-heading">
              <h2 id="connected-apps-heading" className="text-sm font-medium">
                Connected apps
              </h2>
              <p className="text-muted-foreground text-sm">
                Apps you approved in the browser. They read issues as you until you disconnect them.
              </p>
              <ConnectedAppsSection />
            </section>
          )}

          <section className="space-y-3" aria-labelledby="connect-assistant-heading">
            <h2 id="connect-assistant-heading" className="text-sm font-medium">
              Connect an AI assistant
            </h2>
            <ConnectAssistant oauthEnabled={oauthEnabled} />
          </section>
        </TabsContent>
      </Tabs>
    </>
  );
}
