import { Copy } from "lucide-react";

import { Button } from "@/components/ui/button";
import { copyToClipboard } from "@/lib/clipboard";

import {
  claudeCodeCommand,
  claudeCodeOAuthCommand,
  codexConfig,
  codexOAuthConfig,
  geminiCliCommand,
  geminiCliOAuthCommand,
  mcpEndpoint,
  vsCodeConfig
} from "./mcpConnection";

interface SnippetProps {
  label: string;
  value: string;
}

function Snippet({ label, value }: SnippetProps) {
  return (
    <div className="min-w-0 space-y-1">
      <div className="flex items-center justify-between gap-2">
        <p className="text-xs font-medium">{label}</p>
        <Button type="button" variant="ghost" size="sm" onClick={() => void copyToClipboard(value, label)}>
          <Copy aria-hidden="true" />
          Copy
        </Button>
      </div>
      <pre aria-label={label} className="bg-muted max-w-full overflow-x-auto rounded-md px-3 py-2 font-mono text-xs">
        {value}
      </pre>
    </div>
  );
}

interface ConnectAssistantProps {
  oauthEnabled: boolean;
}

export function ConnectAssistant({ oauthEnabled }: ConnectAssistantProps) {
  const origin = window.location.origin;
  return (
    <div className="min-w-0 space-y-3 text-sm">
      {oauthEnabled && (
        <>
          <p className="text-muted-foreground">
            The URL <code className="font-mono break-all">{mcpEndpoint(origin)}</code> alone is enough for clients that
            support MCP sign-in, such as Claude.ai connectors and Claude Code: they open this dashboard to ask for your
            approval, and the app then appears under Your connected apps.
          </p>
          <Snippet label="Claude Code, sign in with the browser" value={claudeCodeOAuthCommand(origin)} />
          <Snippet label="Codex CLI, sign in with the browser" value={codexOAuthConfig(origin)} />
          <Snippet label="Gemini CLI, sign in with the browser" value={geminiCliOAuthCommand(origin)} />
          <p className="text-muted-foreground">Clients without MCP sign-in take a personal MCP token instead.</p>
        </>
      )}
      <p className="text-muted-foreground">
        Point any MCP client at <code className="font-mono break-all">{mcpEndpoint(origin)}</code> (Streamable HTTP)
        with the header <code className="font-mono">Authorization: Bearer &lt;token&gt;</code>.
      </p>
      <Snippet label="Claude Code" value={claudeCodeCommand(origin, "<token>")} />
      <Snippet label="Codex CLI" value={codexConfig(origin)} />
      <Snippet label="Gemini CLI" value={geminiCliCommand(origin, "<token>")} />
      <Snippet label="VS Code (.mcp.json, token in POLUNDRA_TOKEN)" value={vsCodeConfig(origin)} />
    </div>
  );
}
