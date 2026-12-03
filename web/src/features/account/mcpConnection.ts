export function mcpEndpoint(origin: string): string {
  return `${origin}/mcp`;
}

export function claudeCodeOAuthCommand(origin: string): string {
  return `claude mcp add --transport http faultline ${mcpEndpoint(origin)}`;
}

export function claudeCodeCommand(origin: string, token: string): string {
  return `claude mcp add --transport http faultline ${mcpEndpoint(origin)} --header "Authorization: Bearer ${token}"`;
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
