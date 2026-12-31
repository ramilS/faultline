export function mcpEndpoint(origin: string): string {
  return `${origin}/mcp`;
}

export function claudeCodeOAuthCommand(origin: string): string {
  return `claude mcp add --transport http polundra ${mcpEndpoint(origin)}`;
}

export function claudeCodeCommand(origin: string, token: string): string {
  return `claude mcp add --transport http polundra ${mcpEndpoint(origin)} --header "Authorization: Bearer ${token}"`;
}

export function geminiCliOAuthCommand(origin: string): string {
  return `gemini mcp add --transport http polundra ${mcpEndpoint(origin)}\n# then, inside Gemini CLI: /mcp auth polundra`;
}

export function geminiCliCommand(origin: string, token: string): string {
  return `gemini mcp add --transport http --header "Authorization: Bearer ${token}" polundra ${mcpEndpoint(origin)}`;
}

export function codexOAuthConfig(origin: string): string {
  return `# ~/.codex/config.toml\n[mcp_servers.polundra]\nurl = "${mcpEndpoint(origin)}"\n\n# then: codex mcp login polundra`;
}

export function codexConfig(origin: string): string {
  return `# ~/.codex/config.toml, token in POLUNDRA_TOKEN\n[mcp_servers.polundra]\nurl = "${mcpEndpoint(origin)}"\nbearer_token_env_var = "POLUNDRA_TOKEN"`;
}

/** VS Code reads `${NAME}` from the environment of the host that connects the server. */
export function vsCodeConfig(origin: string): string {
  const config = {
    mcpServers: {
      polundra: {
        type: "http",
        url: mcpEndpoint(origin),
        headers: { Authorization: "Bearer ${POLUNDRA_TOKEN}" }
      }
    }
  };
  return JSON.stringify(config, null, 2);
}
