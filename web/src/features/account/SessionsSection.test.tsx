import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("@/apiClient", () => ({
  api: { listSessions: vi.fn(), revokeSession: vi.fn(), revokeOtherSessions: vi.fn() }
}));

import { toast } from "sonner";

import { type AccountSession, ApiError } from "@/api";
import { api } from "@/apiClient";

import { SessionsSection } from "./SessionsSection";

const listSessions = vi.mocked(api.listSessions);
const revokeSession = vi.mocked(api.revokeSession);
const revokeOtherSessions = vi.mocked(api.revokeOtherSessions);

const laptop: AccountSession = {
  id: 1,
  user_agent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Chrome/131.0.0.0 Safari/537.36",
  created_at: "2026-12-01T10:00:00Z",
  last_seen_at: "2026-12-03T09:00:00Z",
  expires_at: "2026-12-08T10:00:00Z",
  current: true
};
const phone: AccountSession = {
  id: 2,
  user_agent: "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) Version/18.1 Mobile/15E148 Safari/604.1",
  created_at: "2026-11-30T10:00:00Z",
  last_seen_at: "2026-12-02T09:00:00Z",
  expires_at: "2026-12-07T10:00:00Z",
  current: false
};

afterEach(() => {
  vi.clearAllMocks();
});

describe("SessionsSection", () => {
  it("marks this device and offers sign-out only for the others", async () => {
    listSessions.mockResolvedValue([laptop, phone]);
    render(<SessionsSection />);

    const list = await screen.findByRole("list", { name: "Active sessions" });
    const rows = within(list).getAllByRole("listitem");
    expect(within(rows[0]).getByText("Chrome on macOS")).toBeDefined();
    expect(within(rows[0]).getByText("This device")).toBeDefined();
    expect(within(rows[0]).queryByRole("button")).toBeNull();
    expect(within(rows[1]).getByText("Safari on iOS")).toBeDefined();
    expect(within(rows[1]).getByRole("button", { name: "Sign out Safari on iOS" })).toBeDefined();
  });

  it("signs out another session and shows the list without it", async () => {
    listSessions.mockResolvedValueOnce([laptop, phone]).mockResolvedValueOnce([laptop]);
    revokeSession.mockResolvedValue();
    render(<SessionsSection />);

    fireEvent.click(await screen.findByRole("button", { name: "Sign out Safari on iOS" }));

    await waitFor(() => expect(screen.queryByText("Safari on iOS")).toBeNull());
    expect(revokeSession).toHaveBeenCalledWith(2);
    expect(toast.success).toHaveBeenCalledWith("Signed out Safari on iOS.");
    expect(screen.getByText("You are not signed in anywhere else.")).toBeDefined();
  });

  it("signs out every other session at once", async () => {
    listSessions.mockResolvedValueOnce([laptop, phone]).mockResolvedValueOnce([laptop]);
    revokeOtherSessions.mockResolvedValue();
    render(<SessionsSection />);

    fireEvent.click(await screen.findByRole("button", { name: "Sign out of all other sessions" }));

    expect(await screen.findByText("You are not signed in anywhere else.")).toBeDefined();
    expect(revokeOtherSessions).toHaveBeenCalledTimes(1);
  });

  it("says why a sign-out failed and keeps the session listed", async () => {
    listSessions.mockResolvedValue([laptop, phone]);
    revokeSession.mockRejectedValue(new ApiError(500, "internal server error", null));
    render(<SessionsSection />);

    fireEvent.click(await screen.findByRole("button", { name: "Sign out Safari on iOS" }));

    await waitFor(() => expect(toast.error).toHaveBeenCalledWith("internal server error"));
    expect(screen.getByText("Safari on iOS")).toBeDefined();
    expect(toast.success).not.toHaveBeenCalled();
  });

  it("treats a session that already ended as signed out", async () => {
    listSessions.mockResolvedValueOnce([laptop, phone]).mockResolvedValueOnce([laptop]);
    revokeSession.mockRejectedValue(new ApiError(404, "session not found", null));
    render(<SessionsSection />);

    fireEvent.click(await screen.findByRole("button", { name: "Sign out Safari on iOS" }));

    await waitFor(() => expect(screen.queryByText("Safari on iOS")).toBeNull());
    expect(toast.error).not.toHaveBeenCalled();
  });

  it("offers a retry when the sessions cannot be loaded", async () => {
    listSessions.mockRejectedValueOnce(new ApiError(500, "internal server error", null)).mockResolvedValueOnce([laptop]);
    render(<SessionsSection />);

    fireEvent.click(await screen.findByRole("button", { name: "Try again" }));

    expect(await screen.findByText("Chrome on macOS")).toBeDefined();
  });
});
