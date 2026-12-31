import { Bot } from "lucide-react";
import { useEffect, useState } from "react";

import { fetchAuthProviders } from "@/api";
import { PageHeader } from "@/components/PageHeader";
import { SettingsCard } from "@/components/SettingsCard";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { useSession } from "@/features/auth/SessionProvider";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";

import { AgentsSection } from "./AgentsSection";
import { ApiTokensSection } from "./ApiTokensSection";
import { ConnectAssistant } from "./ConnectAssistant";
import { ConnectedAppsSection } from "./ConnectedAppsSection";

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

export function AssistantsPage() {
  const { session } = useSession();
  useDocumentTitle("AI assistants");
  const oauthEnabled = useMcpOAuthEnabled();

  if (session.state !== "authenticated") {
    return null;
  }

  const isOwner = session.user.role === "owner";

  return (
    <>
      <PageHeader title="AI assistants" description="Connect AI to Faultline over MCP: assistants that act as you, and agents that work on their own.">
        <ConnectAssistantDialog oauthEnabled={oauthEnabled} />
      </PageHeader>

      <div className="max-w-3xl space-y-4 p-4 sm:p-6">
        <SettingsCard
          id="api-tokens"
          title="Your API tokens"
          description="Tokens let AI assistants and scripts act as you through the MCP endpoint, with the access you choose. They see exactly the projects you see."
        >
          <ApiTokensSection oauthEnabled={oauthEnabled} isOwner={isOwner} />
        </SettingsCard>

        {oauthEnabled && (
          <SettingsCard
            id="connected-apps"
            title="Your connected apps"
            description="Apps you approved in the browser. They act as you, with the access you chose, until you disconnect them."
          >
            <ConnectedAppsSection />
          </SettingsCard>
        )}

        {isOwner && <AgentsSection />}
      </div>
    </>
  );
}
