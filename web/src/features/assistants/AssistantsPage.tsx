import { Bot } from "lucide-react";
import { useEffect, useState } from "react";

import { fetchAuthProviders } from "@/api";
import { PageHeader } from "@/components/PageHeader";
import { SettingsCard } from "@/components/SettingsCard";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { Skeleton } from "@/components/ui/skeleton";
import { useSession } from "@/features/auth/SessionProvider";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";

import { AgentsSection } from "./AgentsSection";
import { ApiTokensSection } from "./ApiTokensSection";
import { ConnectAssistant } from "./ConnectAssistant";
import { ConnectedAppsSection } from "./ConnectedAppsSection";

function useMcpOAuthEnabled(): boolean | null {
  const [enabled, setEnabled] = useState<boolean | null>(null);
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

function tokensDescription(oauthEnabled: boolean, isOwner: boolean): string {
  const audience = oauthEnabled ? "For AI assistants that cannot sign in with the browser." : "For connecting AI assistants.";
  const unattended = isOwner ? "create an agent below" : "ask an owner to create an agent";
  return `${audience} A token acts as you, with the access you choose, and sees exactly the projects you see. For work without a person at hand, ${unattended} instead.`;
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
      <PageHeader title="AI assistants" description="Connect AI to Polundra over MCP: assistants that act as you, and agents that work on their own.">
        <ConnectAssistantDialog oauthEnabled={oauthEnabled === true} />
      </PageHeader>

      <div className="max-w-3xl space-y-4 p-4 sm:p-6">
        {oauthEnabled === null && <Skeleton className="h-40 w-full" />}

        {oauthEnabled === true && (
          <SettingsCard
            id="connected-apps"
            title="Your connected apps"
            description="Apps you approved in the browser. They act as you, with the access you chose, until you disconnect them."
          >
            <ConnectedAppsSection />
          </SettingsCard>
        )}

        {oauthEnabled !== null && (
          <SettingsCard id="api-tokens" title="Personal MCP tokens" description={tokensDescription(oauthEnabled, isOwner)}>
            <ApiTokensSection isOwner={isOwner} />
          </SettingsCard>
        )}

        {isOwner && <AgentsSection />}
      </div>
    </>
  );
}
