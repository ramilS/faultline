import { Navigate, useSearchParams } from "react-router-dom";

import { PageHeader } from "@/components/PageHeader";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { accountTabFrom, movedToAssistants } from "@/features/account/accountTabs";
import { SessionsSection } from "@/features/account/SessionsSection";
import { SettingRow, SettingsCard } from "@/components/SettingsCard";
import { SignInSection } from "@/features/account/SignInSection";
import { TelegramSection } from "@/features/account/TelegramSection";
import { useSession } from "@/features/auth/SessionProvider";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";

const ROLE_EXPLANATION = {
  owner: "Owners manage projects, ingest keys, notifications and users.",
  member: "Members can read and triage. Ingest keys, grouping rules and users are managed by an owner."
} as const;

export function AccountPage() {
  const { session } = useSession();
  useDocumentTitle("Account");
  const [searchParams, setSearchParams] = useSearchParams();
  const requestedTab = searchParams.get("tab");
  const activeTab = accountTabFrom(requestedTab);

  if (session.state !== "authenticated") {
    return null;
  }

  if (movedToAssistants(requestedTab)) {
    return <Navigate to="/settings/assistants" replace />;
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
      </Tabs>
    </>
  );
}
