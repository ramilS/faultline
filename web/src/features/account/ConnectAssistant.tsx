import { Copy } from "lucide-react";

import { Button } from "@/components/ui/button";
import { copyToClipboard } from "@/lib/clipboard";

import { claudeCodeCommand, claudeCodeOAuthCommand, mcpEndpoint, vsCodeConfig } from "./mcpConnection";

interface SnippetProps {
  label: string;
  value: string;
}

function Snippet({ label, value }: SnippetProps) {
  return (
    <div className="space-y-1">
      <p className="text-xs font-medium">{label}</p>
      <div className="flex w-full items-start gap-2">
        <pre
          aria-label={label}
          className="bg-muted min-w-0 flex-1 overflow-x-auto rounded-md px-3 py-2 font-mono text-xs whitespace-pre-wrap break-all"
        >
          {value}
        </pre>
        <Button type="button" variant="outline" size="sm" onClick={() => void copyToClipboard(value, label)}>
          <Copy aria-hidden="true" />
          Copy
        </Button>
      </div>
    </div>
  );
}

interface ConnectAssistantProps {
  oauthEnabled: boolean;
}

export function ConnectAssistant({ oauthEnabled }: ConnectAssistantProps) {
  const origin = window.location.origin;
  return (
    <div className="space-y-3 text-sm">
      {oauthEnabled && (
        <>
          <p className="text-muted-foreground">
            The URL <code className="font-mono break-all">{mcpEndpoint(origin)}</code> alone is enough for clients that
            support MCP sign-in, such as Claude.ai connectors and Claude Code: they open this dashboard to ask for your
            approval, and the app then appears under Connected apps.
          </p>
          <Snippet label="Claude Code, sign in with the browser" value={claudeCodeOAuthCommand(origin)} />
          <p className="text-muted-foreground">Clients without MCP sign-in take a personal API token instead.</p>
        </>
      )}
      <p className="text-muted-foreground">
        Point any MCP client at <code className="font-mono break-all">{mcpEndpoint(origin)}</code> (Streamable HTTP)
        with the header <code className="font-mono">Authorization: Bearer &lt;token&gt;</code>.
      </p>
      <Snippet label="Claude Code" value={claudeCodeCommand(origin, "<token>")} />
      <Snippet label="VS Code (.mcp.json, token in FAULTLINE_TOKEN)" value={vsCodeConfig(origin)} />
    </div>
  );
}
