import { Copy } from "lucide-react";

import { Button } from "@/components/ui/button";
import { copyToClipboard } from "@/lib/clipboard";

import { claudeCodeCommand, mcpEndpoint, vsCodeConfig } from "./mcpConnection";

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

export function ConnectAssistant() {
  const origin = window.location.origin;
  return (
    <div className="space-y-3 text-sm">
      <p className="text-muted-foreground">
        Point any MCP client at <code className="font-mono break-all">{mcpEndpoint(origin)}</code> (Streamable HTTP)
        with the header <code className="font-mono">Authorization: Bearer &lt;token&gt;</code>.
      </p>
      <Snippet label="Claude Code" value={claudeCodeCommand(origin, "<token>")} />
      <Snippet label="VS Code (.mcp.json, token in FAULTLINE_TOKEN)" value={vsCodeConfig(origin)} />
    </div>
  );
}
