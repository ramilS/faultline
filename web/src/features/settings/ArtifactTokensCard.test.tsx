import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const signedIn = vi.hoisted(() => ({ role: "owner" as "owner" | "member" }));

vi.mock("@/features/auth/SessionProvider", () => ({
  useSession: () => ({
    session: { state: "authenticated", user: { id: 1, name: "Ada", email: "ada@example.com", role: signedIn.role } }
  })
}));

vi.mock("@/lib/clipboard", () => ({ copyToClipboard: vi.fn() }));

vi.mock("@/apiClient", () => ({
  api: {
    listArtifactTokens: vi.fn(),
    createArtifactToken: vi.fn(),
    revokeArtifactToken: vi.fn()
  }
}));

import { ApiError, type ArtifactToken } from "@/api";
import { api } from "@/apiClient";

import { ArtifactTokensCard } from "./ArtifactTokensCard";

const listArtifactTokens = vi.mocked(api.listArtifactTokens);
const createArtifactToken = vi.mocked(api.createArtifactToken);
const revokeArtifactToken = vi.mocked(api.revokeArtifactToken);

function buildToken(overrides: Partial<ArtifactToken> = {}): ArtifactToken {
  return {
    id: 3,
    project_id: 1,
    name: "gradle",
    token_prefix: "fla_ab12",
    created_at: "2026-09-28T08:00:00Z",
    last_used_at: null,
    revoked_at: null,
    ...overrides
  };
}

function renderCard() {
  return render(<ArtifactTokensCard slug="acme" />);
}

describe("ArtifactTokensCard", () => {
  beforeEach(() => {
    signedIn.role = "owner";
    listArtifactTokens.mockReset();
    createArtifactToken.mockReset();
    revokeArtifactToken.mockReset();
  });

  it("lists each token by name and prefix, never a raw value", async () => {
    listArtifactTokens.mockResolvedValue([buildToken({ name: "ci-release", token_prefix: "fla_zz99" })]);

    renderCard();

    expect(await screen.findByText("ci-release")).toBeDefined();
    expect(screen.getByText("fla_zz99…")).toBeDefined();
    expect(listArtifactTokens).toHaveBeenCalledWith("acme");
  });

  it("says a token that has never been used has never been used", async () => {
    listArtifactTokens.mockResolvedValue([buildToken({ last_used_at: null })]);

    renderCard();

    expect(await screen.findByText("Never")).toBeDefined();
  });

  it("offers an owner the first token when there are none", async () => {
    listArtifactTokens.mockResolvedValue([]);

    renderCard();

    expect(await screen.findByText("No artifact tokens yet")).toBeDefined();
    expect(screen.getAllByRole("button", { name: "New artifact token" })).toHaveLength(1);
  });

  it("reveals the raw token once after creating it and refreshes the list", async () => {
    listArtifactTokens.mockResolvedValueOnce([]).mockResolvedValueOnce([buildToken({ name: "gradle" })]);
    createArtifactToken.mockResolvedValue({ token: buildToken({ name: "gradle" }), raw_token: "fla_the_raw_secret" });
    renderCard();
    await screen.findByText("No artifact tokens yet");

    fireEvent.click(screen.getByRole("button", { name: "New artifact token" }));
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "  gradle  " } });
    fireEvent.click(screen.getByRole("button", { name: "Create token" }));

    expect(await screen.findByText("fla_the_raw_secret")).toBeDefined();
    expect(createArtifactToken).toHaveBeenCalledWith("acme", "gradle");
    await waitFor(() => expect(listArtifactTokens).toHaveBeenCalledTimes(2));
    expect(await screen.findByText("fla_ab12…")).toBeDefined();
  });

  it("asks for a name instead of sending a blank one", async () => {
    listArtifactTokens.mockResolvedValue([]);
    renderCard();
    await screen.findByText("No artifact tokens yet");

    fireEvent.click(screen.getByRole("button", { name: "New artifact token" }));
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "   " } });
    fireEvent.click(screen.getByRole("button", { name: "Create token" }));

    expect(await screen.findByRole("alert")).toBeDefined();
    expect(createArtifactToken).not.toHaveBeenCalled();
  });

  it("shows the server's reason when creation fails, without revealing anything", async () => {
    listArtifactTokens.mockResolvedValue([]);
    createArtifactToken.mockRejectedValue(new ApiError(500, "internal server error", null));
    renderCard();
    await screen.findByText("No artifact tokens yet");

    fireEvent.click(screen.getByRole("button", { name: "New artifact token" }));
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "gradle" } });
    fireEvent.click(screen.getByRole("button", { name: "Create token" }));

    expect(await screen.findByText("internal server error")).toBeDefined();
    expect(screen.queryByText("New artifact token created")).toBeNull();
  });

  it("revokes only after confirmation, then refreshes the list", async () => {
    listArtifactTokens
      .mockResolvedValueOnce([buildToken({ id: 3 })])
      .mockResolvedValueOnce([buildToken({ id: 3, revoked_at: "2026-09-29T08:00:00Z" })]);
    revokeArtifactToken.mockResolvedValue(undefined);
    renderCard();

    fireEvent.click(await screen.findByRole("button", { name: "Revoke gradle" }));
    expect(revokeArtifactToken).not.toHaveBeenCalled();
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Revoke token" }));

    await waitFor(() => expect(revokeArtifactToken).toHaveBeenCalledWith("acme", 3));
    expect(await screen.findByText("Revoked")).toBeDefined();
    expect(screen.queryByRole("button", { name: "Revoke gradle" })).toBeNull();
  });

  it("leaves a revoked token with no action", async () => {
    listArtifactTokens.mockResolvedValue([buildToken({ revoked_at: "2026-09-29T08:00:00Z" })]);

    renderCard();

    expect(await screen.findByText("Revoked")).toBeDefined();
    expect(screen.queryByRole("button", { name: /Revoke/ })).toBeNull();
  });

  it("lets a member read the list but neither create nor revoke, and says why", async () => {
    signedIn.role = "member";
    listArtifactTokens.mockResolvedValue([buildToken()]);

    renderCard();

    expect(await screen.findByText("gradle")).toBeDefined();
    expect(screen.queryByRole("button", { name: /New artifact token/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /Revoke/ })).toBeNull();
    expect(screen.getByText(/managed by an owner/)).toBeDefined();
  });
});
