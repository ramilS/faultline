import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("@/apiClient", () => ({
  api: { listApiTokens: vi.fn(), createApiToken: vi.fn(), revokeApiToken: vi.fn() }
}));

import type { ApiToken } from "@/api";
import { api } from "@/apiClient";

import { ApiTokensSection } from "./ApiTokensSection";
import { claudeCodeCommand, vsCodeConfig } from "./mcpConnection";

// Radix Select opens on pointerdown and probes pointer capture and scrolling
// APIs that jsdom does not implement.
Element.prototype.hasPointerCapture ??= () => false;
Element.prototype.setPointerCapture ??= () => {};
Element.prototype.releasePointerCapture ??= () => {};
Element.prototype.scrollIntoView ??= () => {};

const listApiTokens = vi.mocked(api.listApiTokens);
const createApiToken = vi.mocked(api.createApiToken);
const revokeApiToken = vi.mocked(api.revokeApiToken);

const laptop: ApiToken = {
  id: 4,
  name: "Claude Code",
  token_prefix: "AbCdEfGhIjKlMnOp",
  scope: "read",
  created_at: "2026-12-01T10:00:00Z",
  last_used_at: null,
  expires_at: "2099-03-01T10:00:00Z",
  revoked_at: null
};

afterEach(() => {
  vi.clearAllMocks();
});

describe("claudeCodeCommand", () => {
  it("adds the instance's MCP endpoint with the token as a bearer header", () => {
    expect(claudeCodeCommand("https://polundra.example.com", "fl_pat_x_y")).toBe(
      'claude mcp add --transport http polundra https://polundra.example.com/mcp --header "Authorization: Bearer fl_pat_x_y"'
    );
  });
});

describe("vsCodeConfig", () => {
  it("declares an HTTP server whose bearer token comes from the environment", () => {
    expect(JSON.parse(vsCodeConfig("https://polundra.example.com"))).toEqual({
      mcpServers: {
        polundra: {
          type: "http",
          url: "https://polundra.example.com/mcp",
          headers: { Authorization: "Bearer ${POLUNDRA_TOKEN}" }
        }
      }
    });
  });
});

describe("ApiTokensSection", () => {
  it("shows a new token once, with the command that connects Claude Code", async () => {
    listApiTokens.mockResolvedValueOnce([]).mockResolvedValueOnce([laptop]);
    createApiToken.mockResolvedValue({ token: laptop, raw_token: "fl_pat_secret_value" });
    render(<ApiTokensSection oauthEnabled={false} isOwner={false} />);

    await screen.findByText("You have no personal MCP tokens.");
    fireEvent.click(screen.getByRole("button", { name: "New token" }));
    fireEvent.change(screen.getByLabelText("Token name"), { target: { value: "  Claude Code  " } });
    fireEvent.click(screen.getByRole("button", { name: "Create token" }));

    expect((await screen.findByLabelText("MCP token")).textContent).toBe("fl_pat_secret_value");
    expect(screen.getByLabelText("Claude Code command").textContent).toBe(
      `claude mcp add --transport http polundra ${window.location.origin}/mcp --header "Authorization: Bearer fl_pat_secret_value"`
    );
    expect(createApiToken).toHaveBeenCalledWith("Claude Code", 90, "read");

    const dismiss = screen.getByRole("button", { name: "I have stored it" });
    expect(screen.getByRole("alert").contains(dismiss)).toBe(false);
    fireEvent.click(dismiss);
    expect(screen.queryByLabelText("MCP token")).toBeNull();
    await screen.findByRole("list", { name: "Personal MCP tokens" });
  });

  it("creates a read and write token when that access is chosen, and lists each token's access", async () => {
    const writer: ApiToken = { ...laptop, id: 5, name: "Assistant", scope: "read_write" };
    listApiTokens.mockResolvedValueOnce([laptop]).mockResolvedValueOnce([laptop, writer]);
    createApiToken.mockResolvedValue({ token: writer, raw_token: "fl_pat_writer" });
    render(<ApiTokensSection oauthEnabled={false} isOwner={false} />);

    const list = await screen.findByRole("list", { name: "Personal MCP tokens" });
    expect(within(list).getByText("Read only")).toBeDefined();
    fireEvent.click(screen.getByRole("button", { name: "New token" }));
    fireEvent.change(screen.getByLabelText("Token name"), { target: { value: "Assistant" } });
    fireEvent.pointerDown(screen.getByLabelText("Access"), { button: 0, ctrlKey: false, pointerType: "mouse" });
    fireEvent.click(screen.getByRole("option", { name: "Read and write" }));
    expect(screen.getByText(/can also resolve, ignore, reopen and assign issues/)).toBeDefined();
    fireEvent.click(screen.getByRole("button", { name: "Create token" }));

    await screen.findByLabelText("MCP token");
    expect(createApiToken).toHaveBeenCalledWith("Assistant", 90, "read_write");
    fireEvent.click(screen.getByRole("button", { name: "I have stored it" }));
    const [, second] = within(await screen.findByRole("list", { name: "Personal MCP tokens" })).getAllByRole("listitem");
    expect(within(second).getByText("Read and write")).toBeDefined();
  });

  it("lets an owner create an admin token and marks it in the list", async () => {
    const admin: ApiToken = { ...laptop, id: 6, name: "Setup", scope: "admin" };
    listApiTokens.mockResolvedValueOnce([]).mockResolvedValueOnce([admin]);
    createApiToken.mockResolvedValue({ token: admin, raw_token: "fl_pat_admin" });
    render(<ApiTokensSection oauthEnabled={false} isOwner />);

    await screen.findByText("You have no personal MCP tokens.");
    fireEvent.click(screen.getByRole("button", { name: "New token" }));
    expect(screen.getByLabelText("Access").textContent).toBe("Read only");
    fireEvent.change(screen.getByLabelText("Token name"), { target: { value: "Setup" } });
    fireEvent.pointerDown(screen.getByLabelText("Access"), { button: 0, ctrlKey: false, pointerType: "mouse" });
    fireEvent.click(screen.getByRole("option", { name: "Admin" }));
    expect(screen.getByText(/cannot read issues or events/)).toBeDefined();
    fireEvent.click(screen.getByRole("button", { name: "Create token" }));

    await screen.findByText(/has admin access to every project until it expires or is revoked/);
    expect(createApiToken).toHaveBeenCalledWith("Setup", 90, "admin");
    fireEvent.click(screen.getByRole("button", { name: "I have stored it" }));
    expect(within(await screen.findByRole("list", { name: "Personal MCP tokens" })).getByText("Admin")).toBeDefined();
  });

  it("does not offer admin access to a member", async () => {
    listApiTokens.mockResolvedValue([]);
    render(<ApiTokensSection oauthEnabled={false} isOwner={false} />);

    await screen.findByText("You have no personal MCP tokens.");
    fireEvent.click(screen.getByRole("button", { name: "New token" }));
    fireEvent.pointerDown(screen.getByLabelText("Access"), { button: 0, ctrlKey: false, pointerType: "mouse" });
    expect(screen.getAllByRole("option").map((option) => option.textContent)).toEqual(["Read only", "Read and write"]);
  });

  it("offers only tokens that expire", async () => {
    listApiTokens.mockResolvedValue([]);
    render(<ApiTokensSection oauthEnabled={false} isOwner={false} />);

    fireEvent.click(screen.getByRole("button", { name: "New token" }));
    fireEvent.pointerDown(screen.getByLabelText("Expires after"), { button: 0, ctrlKey: false, pointerType: "mouse" });
    expect(screen.getAllByRole("option").map((option) => option.textContent)).toEqual(["30 days", "90 days", "1 year"]);
  });

  it("asks for a name instead of creating an unnamed token", async () => {
    listApiTokens.mockResolvedValue([]);
    render(<ApiTokensSection oauthEnabled={false} isOwner={false} />);

    await screen.findByText("You have no personal MCP tokens.");
    fireEvent.click(screen.getByRole("button", { name: "New token" }));
    fireEvent.click(screen.getByRole("button", { name: "Create token" }));

    expect((await screen.findByRole("alert")).textContent).toBe(
      "Name it for the client that will use it, such as Claude Code."
    );
    expect(createApiToken).not.toHaveBeenCalled();
  });

  it("revokes a token only after confirmation", async () => {
    listApiTokens
      .mockResolvedValueOnce([laptop])
      .mockResolvedValueOnce([{ ...laptop, revoked_at: "2026-12-03T10:00:00Z" }]);
    revokeApiToken.mockResolvedValue();
    render(<ApiTokensSection oauthEnabled={false} isOwner={false} />);

    fireEvent.click(await screen.findByRole("button", { name: "Revoke Claude Code" }));
    expect(revokeApiToken).not.toHaveBeenCalled();
    fireEvent.click(await screen.findByRole("button", { name: "Revoke token" }));

    await waitFor(() => expect(revokeApiToken).toHaveBeenCalledWith(4));
    const list = await screen.findByRole("list", { name: "Personal MCP tokens" });
    await waitFor(() => expect(within(list).getByText("Revoked")).toBeDefined());
    expect(within(list).queryByRole("button", { name: "Revoke Claude Code" })).toBeNull();
  });

  it("marks an expired token and offers no revoke for it", async () => {
    listApiTokens.mockResolvedValue([{ ...laptop, expires_at: "2020-01-01T00:00:00Z" }]);
    render(<ApiTokensSection oauthEnabled={false} isOwner={false} />);

    const list = await screen.findByRole("list", { name: "Personal MCP tokens" });
    expect(within(list).getByText("Expired")).toBeDefined();
    expect(within(list).queryByRole("button", { name: "Revoke Claude Code" })).toBeNull();
  });
});
