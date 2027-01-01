import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("@/apiClient", () => ({
  api: {
    listAgents: vi.fn(),
    createAgent: vi.fn(),
    createAgentToken: vi.fn(),
    revokeAgentToken: vi.fn(),
    patchUser: vi.fn(),
    listProjects: vi.fn()
  }
}));

import { type Agent, ApiError, type ApiToken, type Project } from "@/api";
import { api } from "@/apiClient";

import { AgentsSection } from "./AgentsSection";

// Radix Select opens on pointerdown and probes pointer capture and scrolling
// APIs that jsdom does not implement.
Element.prototype.hasPointerCapture ??= () => false;
Element.prototype.setPointerCapture ??= () => {};
Element.prototype.releasePointerCapture ??= () => {};
Element.prototype.scrollIntoView ??= () => {};

const mocked = vi.mocked(api);

const token: ApiToken = {
  id: 41,
  name: "nightly",
  token_prefix: "AbCdEfGh",
  scope: "read",
  created_at: "2026-12-01T10:00:00Z",
  last_used_at: null,
  expires_at: "2099-03-01T10:00:00Z",
  revoked_at: null
};

const bot: Agent = {
  id: 7,
  name: "Triage bot",
  email: "agent-1@agents.invalid",
  created_at: "2026-12-01T10:00:00Z",
  deactivated_at: null,
  projects: [{ id: 3, slug: "web", name: "Web" }],
  tokens: [token]
};

afterEach(() => {
  vi.clearAllMocks();
});

describe("AgentsSection", () => {
  it("creates an agent with the chosen projects and refuses one without any", async () => {
    mocked.listAgents.mockResolvedValueOnce([]).mockResolvedValueOnce([bot]);
    mocked.listProjects.mockResolvedValue([{ id: 3, slug: "web", name: "Web" } as Project]);
    mocked.createAgent.mockResolvedValue(bot);
    render(<AgentsSection />);

    await screen.findByText("No agents yet.");
    fireEvent.click(screen.getByRole("button", { name: "New agent" }));
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: " Triage bot " } });
    fireEvent.click(screen.getByRole("button", { name: "Create agent" }));
    expect((await screen.findByRole("alert")).textContent).toBe("Choose at least one project.");
    expect(mocked.createAgent).not.toHaveBeenCalled();

    fireEvent.click(await screen.findByLabelText("Include Web"));
    fireEvent.click(screen.getByRole("button", { name: "Create agent" }));

    expect(await screen.findByText("Reads Web")).toBeDefined();
    expect(mocked.createAgent).toHaveBeenCalledWith("Triage bot", [3]);
  });

  it("keeps the form open with the server's refusal", async () => {
    mocked.listAgents.mockResolvedValue([]);
    mocked.listProjects.mockResolvedValue([{ id: 3, slug: "web", name: "Web" } as Project]);
    mocked.createAgent.mockRejectedValue(new ApiError(400, "unknown project id"));
    render(<AgentsSection />);

    await screen.findByText("No agents yet.");
    fireEvent.click(screen.getByRole("button", { name: "New agent" }));
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Bot" } });
    fireEvent.click(await screen.findByLabelText("Include Web"));
    fireEvent.click(screen.getByRole("button", { name: "Create agent" }));

    expect(await screen.findByRole("alert")).toBeDefined();
    expect(screen.getByLabelText<HTMLInputElement>("Name").value).toBe("Bot");
  });

  it("issues an expiring token that only reads unless told otherwise", async () => {
    mocked.listAgents.mockResolvedValue([bot]);
    mocked.createAgentToken.mockResolvedValue({ token, raw_token: "fl_pat_secret" });
    render(<AgentsSection />);

    fireEvent.click(await screen.findByRole("button", { name: "New token for Triage bot" }));
    expect(screen.getByLabelText("Access").textContent).toBe("Read only");
    expect(screen.queryByText(/can steer it/)).toBeNull();
    fireEvent.pointerDown(screen.getByLabelText("Expires after"), { button: 0, ctrlKey: false, pointerType: "mouse" });
    expect(screen.getAllByRole("option").map((option) => option.textContent)).toEqual(["30 days", "90 days", "1 year"]);
    fireEvent.click(screen.getByRole("option", { name: "30 days" }));
    fireEvent.change(screen.getByLabelText("Token name"), { target: { value: "nightly" } });
    fireEvent.click(screen.getByRole("button", { name: "Create token" }));

    expect((await screen.findByLabelText("MCP token")).textContent).toBe("fl_pat_secret");
    expect(mocked.createAgentToken).toHaveBeenCalledWith(7, "nightly", 30, "read");
  });

  it("warns before it issues a token that writes, and never offers admin access", async () => {
    mocked.listAgents.mockResolvedValue([bot]);
    mocked.createAgentToken.mockResolvedValue({ token: { ...token, scope: "read_write" }, raw_token: "fl_pat_secret" });
    render(<AgentsSection />);

    fireEvent.click(await screen.findByRole("button", { name: "New token for Triage bot" }));
    fireEvent.pointerDown(screen.getByLabelText("Access"), { button: 0, ctrlKey: false, pointerType: "mouse" });
    expect(screen.getAllByRole("option").map((option) => option.textContent)).toEqual(["Read only", "Read and write"]);
    fireEvent.click(screen.getByRole("option", { name: "Read and write" }));
    expect(screen.getByText(/Text planted in an event can steer it/)).toBeDefined();
    fireEvent.change(screen.getByLabelText("Token name"), { target: { value: "nightly" } });
    fireEvent.click(screen.getByRole("button", { name: "Create token" }));

    await screen.findByText(/change the status, assignee and title of their issues until it expires or is revoked/);
    expect(mocked.createAgentToken).toHaveBeenCalledWith(7, "nightly", 90, "read_write");
  });

  it("disables an agent only after confirmation, and offers to enable it afterwards", async () => {
    mocked.listAgents.mockResolvedValueOnce([bot]).mockResolvedValueOnce([
      { ...bot, deactivated_at: "2026-12-03T10:00:00Z", tokens: [{ ...token, revoked_at: "2026-12-03T10:00:00Z" }] }
    ]);
    render(<AgentsSection />);

    fireEvent.click(await screen.findByRole("button", { name: "Disable Triage bot" }));
    expect(screen.getByText(/tokens are revoked at once and stay revoked/)).toBeDefined();
    expect(mocked.patchUser).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Disable agent" }));

    await waitFor(() => expect(mocked.patchUser).toHaveBeenCalledWith(7, { deactivated: true }));
    const card = await screen.findByRole("listitem", { name: "Triage bot" });
    expect(await within(card).findByRole("button", { name: "Enable Triage bot" })).toBeDefined();
    expect(within(card).queryByRole("button", { name: "New token for Triage bot" })).toBeNull();
  });

  it("revokes one token of the agent after confirmation", async () => {
    mocked.listAgents.mockResolvedValue([bot]);
    mocked.revokeAgentToken.mockResolvedValue();
    render(<AgentsSection />);

    fireEvent.click(await screen.findByRole("button", { name: "Revoke nightly" }));
    fireEvent.click(await screen.findByRole("button", { name: "Revoke token" }));

    await waitFor(() => expect(mocked.revokeAgentToken).toHaveBeenCalledWith(7, 41));
  });

  it.each([
    { left: "13 days", days: 13, marked: true },
    { left: "15 days", days: 15, marked: false }
  ])("marks a token with $left left: $marked", async ({ days, marked }) => {
    const expiresAt = new Date(Date.now() + days * 24 * 60 * 60 * 1000).toISOString();
    mocked.listAgents.mockResolvedValue([{ ...bot, tokens: [{ ...token, expires_at: expiresAt }] }]);
    render(<AgentsSection />);

    await screen.findByText("nightly");
    expect(screen.queryByText("Expires soon") !== null).toBe(marked);
  });
});
