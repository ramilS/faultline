import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("@/apiClient", () => ({
  api: { listConnectedApps: vi.fn(), revokeConnectedApp: vi.fn() }
}));

import type { ConnectedApp } from "@/api";
import { api } from "@/apiClient";

import { ConnectedAppsSection } from "./ConnectedAppsSection";

const listConnectedApps = vi.mocked(api.listConnectedApps);
const revokeConnectedApp = vi.mocked(api.revokeConnectedApp);

const claude: ConnectedApp = {
  id: 9,
  client_name: "Claude",
  client_host: "claude.ai",
  verified: true,
  scope: "mcp:read mcp:write",
  created_at: "2026-12-01T10:00:00Z",
  last_used_at: "2026-12-02T10:00:00Z"
};
const cli: ConnectedApp = {
  ...claude,
  id: 10,
  client_name: "Some CLI",
  client_host: null,
  verified: false,
  scope: "mcp:read",
  last_used_at: null
};
const setup: ConnectedApp = { ...claude, id: 11, client_name: "Setup", scope: "mcp:admin" };

afterEach(() => {
  vi.clearAllMocks();
});

describe("ConnectedAppsSection", () => {
  it("lists apps with their publisher or an unverified mark", async () => {
    listConnectedApps.mockResolvedValue([claude, cli, setup]);
    render(<ConnectedAppsSection />);

    const list = await screen.findByRole("list", { name: "Connected apps" });
    const [first, second, third] = within(list).getAllByRole("listitem");
    expect(within(first).getByText("claude.ai")).toBeDefined();
    expect(within(first).queryByText("Unverified")).toBeNull();
    expect(within(second).getByText("Unverified")).toBeDefined();
    expect(within(second).getByText(/Never used/)).toBeDefined();
    expect(within(first).getByText("Read and write")).toBeDefined();
    expect(within(second).getByText("Read only")).toBeDefined();
    expect(within(third).getByText("Admin")).toBeDefined();
  });

  it("revokes an app only after confirmation and reloads the list", async () => {
    listConnectedApps.mockResolvedValueOnce([claude]).mockResolvedValueOnce([]);
    revokeConnectedApp.mockResolvedValue(undefined);
    render(<ConnectedAppsSection />);

    fireEvent.click(await screen.findByRole("button", { name: "Disconnect Claude" }));
    expect(revokeConnectedApp).not.toHaveBeenCalled();
    fireEvent.click(await screen.findByRole("button", { name: "Disconnect" }));

    await waitFor(() => expect(revokeConnectedApp).toHaveBeenCalledWith(9));
    await screen.findByText("No apps are connected to your account.");
  });
});
