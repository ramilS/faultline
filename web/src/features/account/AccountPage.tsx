import { Bot } from "lucide-react";
import { useEffect, useState } from "react";
import { useSearchParams } from "react-router-dom";

import { fetchAuthProviders } from "@/api";
import { PageHeader } from "@/components/PageHeader";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { accountTabFrom } from "@/features/account/accountTabs";
import { ApiTokensSection } from "@/features/account/ApiTokensSection";
import { ConnectAssistant } from "@/features/account/ConnectAssistant";
import { ConnectedAppsSection } from "@/features/account/ConnectedAppsSection";
import { SessionsSection } from "@/features/account/SessionsSection";
import { SettingRow, SettingsCard } from "@/features/account/SettingsCard";
import { SignInSection } from "@/features/account/SignInSection";
import { TelegramSection } from "@/features/account/TelegramSection";
import { useSession } from "@/features/auth/SessionProvider";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";

const ROLE_EXPLANATION = {
  owner: "Owners manage projects, ingest keys, notifications and users.",
  member: "Members can read and triage. Ingest keys, grouping rules and users are managed by an owner."
} as const;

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

function ConnectAssistantDialog({ oauthEnabled }: { oauthEnabled: boolean }) {
  return (
    <Dialog>
      <DialogTrigger asChild>
        <Button type="button" variant="outline" size="sm">
          <Bot aria-hidden="true" />
          Connect an AI assistant
        </Button>
      </DialogTrigger>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Connect an AI assistant</DialogTitle>
          <DialogDescription>
            Claude Code, Cursor and other MCP clients search and read issues as you, limited to your projects.
          </DialogDescription>
        </DialogHeader>
        <ConnectAssistant oauthEnabled={oauthEnabled} />
      </DialogContent>
    </Dialog>
  );
}

export function AccountPage() {
  const { session } = useSession();
  useDocumentTitle("Account");
  const [searchParams, setSearchParams] = useSearchParams();
  const activeTab = accountTabFrom(searchParams.get("tab"));
  const oauthEnabled = useMcpOAuthEnabled();

  if (session.state !== "authenticated") {
    return null;
  }

  const { user } = session;

  const selectTab = (tab: string) => {
    setSearchParams(tab === "profile" ? {} : { tab }, { replace: true });
  };

  return (
    <>
      <PageHeader title="Account" />

      <Tabs value={activeTab} onValueChange={selectTab} className="max-w-3xl gap-6 p-4 sm:p-6">
        <TabsList>
          <TabsTrigger value="profile">Profile</TabsTrigger>
          <TabsTrigger value="security">Security</TabsTrigger>
          <TabsTrigger value="notifications">Notifications</TabsTrigger>
          <TabsTrigger value="ai">AI assistants</TabsTrigger>
        </TabsList>

        <TabsContent value="profile" className="space-y-4">
          <SettingsCard id="account-details" title="Your details">
            <div className="divide-border divide-y">
              <SettingRow title="Name" description={user.name} />
              <SettingRow title="Email" description={<span className="font-mono break-all">{user.email}</span>} />
              <SettingRow
                title="Role"
                status={<span className="text-muted-foreground font-normal capitalize">{user.role}</span>}
                description={ROLE_EXPLANATION[user.role]}
              />
            </div>
          </SettingsCard>
        </TabsContent>

        <TabsContent value="security" className="space-y-4">
          <SettingsCard id="sign-in" title="Sign-in">
            <SignInSection />
          </SettingsCard>
          <SettingsCard
            id="sessions"
            title="Sessions"
            description="Every browser signed in to your account. Signing one out ends it on its next request."
          >
            <SessionsSection />
          </SettingsCard>
        </TabsContent>

        <TabsContent value="notifications" className="space-y-4">
          <SettingsCard
            id="telegram"
            title="Telegram"
            description="Link your Telegram account to act on alert buttons and get personal messages."
          >
            <TelegramSection />
          </SettingsCard>
        </TabsContent>

        <TabsContent value="ai" className="space-y-4">
          <SettingsCard
            id="api-tokens"
            title="API tokens"
            description="Tokens let AI assistants and scripts act as you through the MCP endpoint, with the access you choose. They see exactly the projects you see."
            action={<ConnectAssistantDialog oauthEnabled={oauthEnabled} />}
          >
            <ApiTokensSection oauthEnabled={oauthEnabled} isOwner={user.role === "owner"} />
          </SettingsCard>

          {oauthEnabled && (
            <SettingsCard
              id="connected-apps"
              title="Connected apps"
              description="Apps you approved in the browser. They act as you, with the access you chose, until you disconnect them."
            >
              <ConnectedAppsSection />
            </SettingsCard>
          )}
        </TabsContent>
      </Tabs>
    </>
  );
}
