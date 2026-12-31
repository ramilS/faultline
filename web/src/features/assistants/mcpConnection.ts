export function mcpEndpoint(origin: string): string {
  return `${origin}/mcp`;
}

export function claudeCodeOAuthCommand(origin: string): string {
  return `claude mcp add --transport http faultline ${mcpEndpoint(origin)}`;
}

export function claudeCodeCommand(origin: string, token: string): string {
  return `claude mcp add --transport http faultline ${mcpEndpoint(origin)} --header "Authorization: Bearer ${token}"`;
}

export function geminiCliOAuthCommand(origin: string): string {
  return `gemini mcp add --transport http faultline ${mcpEndpoint(origin)}\n# then, inside Gemini CLI: /mcp auth faultline`;
}

export function geminiCliCommand(origin: string, token: string): string {
  return `gemini mcp add --transport http --header "Authorization: Bearer ${token}" faultline ${mcpEndpoint(origin)}`;
}

export function codexOAuthConfig(origin: string): string {
  return `# ~/.codex/config.toml\n[mcp_servers.faultline]\nurl = "${mcpEndpoint(origin)}"\n\n# then: codex mcp login faultline`;
}

export function codexConfig(origin: string): string {
  return `# ~/.codex/config.toml, token in FAULTLINE_TOKEN\n[mcp_servers.faultline]\nurl = "${mcpEndpoint(origin)}"\nbearer_token_env_var = "FAULTLINE_TOKEN"`;
}

/** VS Code reads `${NAME}` from the environment of the host that connects the server. */
export function vsCodeConfig(origin: string): string {
  const config = {
    mcpServers: {
      faultline: {
        type: "http",
        url: mcpEndpoint(origin),
        headers: { Authorization: "Bearer ${FAULTLINE_TOKEN}" }
      }
    }
  };
  return JSON.stringify(config, null, 2);
}
