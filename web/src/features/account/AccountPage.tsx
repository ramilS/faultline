import { useState } from "react";
import { Navigate, useSearchParams } from "react-router-dom";

import { PageHeader } from "@/components/PageHeader";
import { SettingRow, SettingsCard } from "@/components/SettingsCard";
import { Button } from "@/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { AccessSection } from "@/features/account/AccessSection";
import { movedAccountTab } from "@/features/account/movedAccountTab";
import { SessionsSection } from "@/features/account/SessionsSection";
import { SignInSection } from "@/features/account/SignInSection";
import { TelegramSection } from "@/features/account/TelegramSection";
import { useSession } from "@/features/auth/SessionProvider";
import { useTheme } from "@/features/theme/ThemeProvider";
import { THEME_LABELS, THEME_PREFERENCES } from "@/features/theme/ThemeToggle";
import { ChangeNameDialog } from "@/features/users/ChangeNameDialog";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";
import { useScrollToHash } from "@/hooks/useScrollToHash";
import { isThemePreference } from "@/lib/theme";

export function AccountPage() {
  const { session, renameSelf } = useSession();
  const [searchParams] = useSearchParams();
  const [renaming, setRenaming] = useState(false);
  const movedTo = movedAccountTab(searchParams.get("tab"));
  useDocumentTitle("My account");
  useScrollToHash(session.state === "authenticated");

  if (session.state !== "authenticated") {
    return null;
  }
  if (movedTo !== null) {
    return <Navigate to={movedTo} replace />;
  }

  const { user } = session;

  return (
    <>
      <PageHeader title="My account" />

      <div className="max-w-3xl space-y-4 p-4 sm:p-6">
        <SettingsCard id="profile" title="Profile">
          <div className="divide-border divide-y">
            <SettingRow
              title="Name"
              description={<span className="break-words">{user.name}</span>}
              actions={
                <Button type="button" variant="outline" size="sm" onClick={() => setRenaming(true)}>
                  Change name
                </Button>
              }
            />
            <SettingRow title="Email" description={<span className="break-all">{user.email}</span>} />
            <SettingRow title="Theme" description="Saved in this browser." actions={<ThemeSelect />} />
          </div>
        </SettingsCard>

        <SettingsCard id="access" title="My access">
          <AccessSection role={user.role} />
        </SettingsCard>

        <SettingsCard id="sign-in" title="Sign-in & security">
          <SignInSection />
        </SettingsCard>

        <SettingsCard
          id="sessions"
          title="Your sessions"
          description="Every browser signed in to your account. Signing one out ends it on its next request."
        >
          <SessionsSection />
        </SettingsCard>

        <SettingsCard
          id="telegram"
          title="Telegram messages"
          description="Link your Telegram account to act on alert buttons and get personal messages."
        >
          <TelegramSection isOwner={user.role === "owner"} />
        </SettingsCard>
      </div>

      {renaming && (
        <ChangeNameDialog
          title="Change your name"
          currentName={user.name}
          onSave={renameSelf}
          onClose={() => setRenaming(false)}
        />
      )}
    </>
  );
}

function ThemeSelect() {
  const { preference, setPreference } = useTheme();
  return (
    <Select value={preference} onValueChange={(value) => isThemePreference(value) && setPreference(value)}>
      <SelectTrigger size="sm" className="w-32" aria-label="Theme">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {THEME_PREFERENCES.map((value) => (
          <SelectItem key={value} value={value}>
            {THEME_LABELS[value]}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
