import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { IssuePage, ListedIssue } from "@/api";

const listIssues = vi.hoisted(() => vi.fn());

vi.mock("@/apiClient", () => ({
  api: new Proxy(
    {},
    { get: (_, name) => (name === "listIssues" ? listIssues : vi.fn(() => new Promise<never>(() => undefined))) }
  )
}));

vi.mock("@/features/auth/SessionProvider", () => ({
  useSession: () => ({
    session: { state: "authenticated", user: { id: 1, name: "Ada", email: "ada@example.com", role: "member" } }
  })
}));

vi.mock("@/features/projects/ProjectsProvider", () => ({
  useProjects: () => ({ state: { status: "ready", projects: [] }, reload: vi.fn() })
}));

import { IssueStreamPage } from "./IssueStreamPage";

function issue(id: number, overrides: Partial<ListedIssue> = {}): ListedIssue {
  return {
    id,
    project_slug: "web",
    fingerprint: `fp${id}`,
    title: `Issue ${id}`,
    culprit: `module.fn${id}`,
    display_title: "",
    display_culprit: "",
    custom_title: "",
    level: "error",
    status: "unresolved",
    assignee: null,
    times_seen: id,
    users_seen: 1,
    first_seen: "2026-07-25T08:46:29Z",
    last_seen: "2026-07-26T08:38:20Z",
    ignore_until: null,
    resolved_in_release: null,
    counts_24h: [],
    counts_14d: [],
    unseen: false,
    ...overrides
  };
}

function page(...issues: ListedIssue[]): IssuePage {
  return { issues, next_cursor: null };
}

function renderPage() {
  render(
    <MemoryRouter initialEntries={["/web/issues"]}>
      <Routes>
        <Route path="/:slug/issues" element={<IssueStreamPage />} />
      </Routes>
    </MemoryRouter>
  );
}

function rowTitles(): string[] {
  return screen.getAllByRole("link", { name: /^Issue \d+$/ }).map((link) => link.textContent ?? "");
}

function setVisibility(state: DocumentVisibilityState) {
  Object.defineProperty(document, "visibilityState", { configurable: true, get: () => state });
  document.dispatchEvent(new Event("visibilitychange"));
}

describe("IssueStreamPage auto-refresh", () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval", "Date"] });
    window.localStorage.clear();
    listIssues.mockReset();
  });

  afterEach(() => {
    vi.useRealTimers();
    setVisibility("visible");
  });

  it("updates rows in place every 30 seconds and offers new issues instead of inserting them", async () => {
    listIssues.mockResolvedValueOnce(page(issue(1), issue(2)));
    renderPage();
    await waitFor(() => expect(rowTitles()).toEqual(["Issue 1", "Issue 2"]));
    const checkbox = screen.getAllByRole("checkbox", { name: /Select/ })[1];
    fireEvent.click(checkbox);

    listIssues.mockResolvedValueOnce(page(issue(7), issue(2, { title: "Issue 2", times_seen: 99 }), issue(1)));
    await act(async () => {
      vi.advanceTimersByTime(30_000);
    });

    await waitFor(() => expect(screen.getByRole("button", { name: "1 new" })).toBeDefined());
    expect(rowTitles()).toEqual(["Issue 1", "Issue 2"]);
    expect(screen.getByText("99")).toBeDefined();
    expect((screen.getAllByRole("checkbox", { name: /Select/ })[1] as HTMLInputElement).getAttribute("data-state")).toBe(
      "checked"
    );

    listIssues.mockResolvedValueOnce(page(issue(7), issue(2), issue(1)));
    fireEvent.click(screen.getByRole("button", { name: "1 new" }));
    await waitFor(() => expect(rowTitles()).toEqual(["Issue 7", "Issue 2", "Issue 1"]));
  });

  it("polls nothing while the tab is hidden and catches up when it is shown again", async () => {
    listIssues.mockResolvedValue(page(issue(1)));
    renderPage();
    await waitFor(() => expect(listIssues).toHaveBeenCalledTimes(1));

    setVisibility("hidden");
    await act(async () => {
      vi.advanceTimersByTime(90_000);
    });
    expect(listIssues).toHaveBeenCalledTimes(1);

    await act(async () => {
      setVisibility("visible");
    });
    expect(listIssues).toHaveBeenCalledTimes(2);
  });

  it("remembers turning auto-refresh off and then polls nothing", async () => {
    listIssues.mockResolvedValue(page(issue(1)));
    renderPage();
    await waitFor(() => expect(listIssues).toHaveBeenCalledTimes(1));

    fireEvent.click(screen.getByRole("button", { name: "Auto-refresh on" }));
    await act(async () => {
      vi.advanceTimersByTime(60_000);
    });

    expect(listIssues).toHaveBeenCalledTimes(1);
    expect(window.localStorage.getItem("faultline.issues.autoRefresh")).toBe("off");
    expect(screen.getByRole("button", { name: "Auto-refresh off" }).getAttribute("aria-pressed")).toBe("false");
  });
});
