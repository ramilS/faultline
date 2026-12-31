import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const session = vi.hoisted(() => ({ role: "owner" }));

vi.mock("@/features/auth/SessionProvider", () => ({
  useSession: () => ({ session: { state: "authenticated", user: { id: 1, role: session.role } } })
}));
vi.mock("@/apiClient", () => ({
  api: {
    listApiTokens: vi.fn().mockResolvedValue([]),
    listAgents: vi.fn().mockResolvedValue([]),
    listConnectedApps: vi.fn().mockResolvedValue([])
  }
}));
vi.mock("@/api", async (original) => ({
  ...(await original<typeof import("@/api")>()),
  fetchAuthProviders: vi.fn().mockResolvedValue({ mcp_oauth: { enabled: false } })
}));

import { api } from "@/apiClient";

import { AssistantsPage } from "./AssistantsPage";

describe("AssistantsPage", () => {
  beforeEach(() => {
    vi.mocked(api.listAgents).mockClear();
  });

  it("shows an owner their own tokens and the agents", async () => {
    session.role = "owner";
    render(<AssistantsPage />);

    await screen.findByText("You have no API tokens.");
    await screen.findByText("No agents yet.");
    screen.getByRole("region", { name: "Agents" });
  });

  it("shows a member no agents and does not ask for them", async () => {
    session.role = "member";
    render(<AssistantsPage />);

    await screen.findByText("You have no API tokens.");
    expect(screen.queryByRole("region", { name: "Agents" })).toBeNull();
    expect(api.listAgents).not.toHaveBeenCalled();
  });
});
