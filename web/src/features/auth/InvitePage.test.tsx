import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api")>()),
  fetchAuthProviders: vi.fn(),
  lookupInvite: vi.fn(),
  acceptInvite: vi.fn()
}));

vi.mock("@/apiClient", () => ({
  api: { me: vi.fn().mockRejectedValue(new Error("not signed in")) },
  setUnauthorizedListener: vi.fn()
}));

vi.mock("@/features/theme/ThemeToggle", () => ({
  ThemeToggle: () => null
}));

import { acceptInvite, ApiError, fetchAuthProviders, lookupInvite } from "@/api";
import { SessionProvider } from "@/features/auth/SessionProvider";

import { InvitePage } from "./InvitePage";

function renderInvitePage() {
  return render(
    <MemoryRouter initialEntries={["/invite/token-1"]}>
      <SessionProvider>
        <Routes>
          <Route path="/invite/:token" element={<InvitePage />} />
          <Route path="/issues" element={<p>Issue stream</p>} />
        </Routes>
      </SessionProvider>
    </MemoryRouter>
  );
}

describe("InvitePage", () => {
  beforeEach(() => {
    vi.mocked(fetchAuthProviders).mockResolvedValue({ sso: { enabled: false } });
    vi.mocked(lookupInvite).mockResolvedValue({ email: "ann@example.com", expires_at: "2026-12-12T12:00:00Z" });
    vi.mocked(acceptInvite).mockReset();
  });

  it("creates the account with the chosen name and password and lands on the issues", async () => {
    vi.mocked(acceptInvite).mockResolvedValue({ id: 2, name: "Ann", email: "ann@example.com", role: "member" });
    renderInvitePage();

    expect(await screen.findByText("Create your account for ann@example.com.")).toBeTruthy();
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "  Ann " } });
    fireEvent.change(screen.getByLabelText("Password"), { target: { value: "correct horse battery" } });
    fireEvent.click(screen.getByRole("button", { name: "Create account" }));

    expect(await screen.findByText("Issue stream")).toBeTruthy();
    expect(vi.mocked(lookupInvite)).toHaveBeenCalledWith("token-1");
    expect(vi.mocked(acceptInvite)).toHaveBeenCalledWith({ token: "token-1", name: "Ann", password: "correct horse battery" });
  });

  it("refuses a short password before calling the server", async () => {
    renderInvitePage();

    await screen.findByText("Create your account for ann@example.com.");
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Ann" } });
    fireEvent.change(screen.getByLabelText("Password"), { target: { value: "short" } });
    fireEvent.click(screen.getByRole("button", { name: "Create account" }));

    expect((await screen.findByRole("alert")).textContent).toBe("Choose a password of at least 12 characters.");
    expect(vi.mocked(acceptInvite)).not.toHaveBeenCalled();
  });

  it("says a spent link is no longer valid and offers no form", async () => {
    vi.mocked(lookupInvite).mockRejectedValue(new ApiError(410, "this invite is invalid or has expired"));
    renderInvitePage();

    expect((await screen.findByRole("alert")).textContent).toContain("invalid, already used, revoked or expired");
    expect(screen.queryByRole("button", { name: "Create account" })).toBeNull();
  });

  it("offers SSO carrying the invite token when SSO is on", async () => {
    vi.mocked(fetchAuthProviders).mockResolvedValue({ sso: { enabled: true, provider: "google" } });
    renderInvitePage();

    const link = await screen.findByRole("link", { name: "Continue with Google" });
    expect(link.getAttribute("href")).toBe("/api/v1/auth/sso/start?provider=google&invite=token-1");
  });

  it("offers only SSO when members cannot have a password", async () => {
    vi.mocked(fetchAuthProviders).mockResolvedValue({ sso: { enabled: true, provider: "google", required_for_members: true } });
    renderInvitePage();

    expect(await screen.findByRole("link", { name: "Continue with Google" })).toBeTruthy();
    expect(screen.queryByLabelText("Password")).toBeNull();
    expect(screen.queryByRole("button", { name: "Create account" })).toBeNull();
  });
});
