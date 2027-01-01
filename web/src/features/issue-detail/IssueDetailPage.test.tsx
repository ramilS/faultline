import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

const pending = () => new Promise<never>(() => undefined);

vi.mock("@/apiClient", () => ({
  api: new Proxy(
    { getIssue: vi.fn(), recordIssueView: vi.fn(), getIssueTasks: vi.fn(), listIssueEvents: vi.fn(() => new Promise<never>(() => undefined)) },
    { get: (target, key: string) => (key in target ? target[key as keyof typeof target] : vi.fn(pending)) }
  )
}));

vi.mock("@/lib/clipboard", () => ({ copyToClipboard: vi.fn() }));

vi.mock("@/features/projects/ProjectsProvider", () => ({
  useProjects: () => ({ state: { status: "loading" }, reload: vi.fn() })
}));

vi.mock("@/features/auth/SessionProvider", () => ({
  useSession: () => ({ session: { state: "authenticated", user: { id: 1, role: "member" } }, signOut: vi.fn() })
}));

import type { IssueDetail, MergedIssue } from "@/api";
import { api } from "@/apiClient";
import { copyToClipboard } from "@/lib/clipboard";

import { IssueDetailPage } from "./IssueDetailPage";

const getIssue = vi.mocked(api.getIssue);
const recordIssueView = vi.mocked(api.recordIssueView);
const getIssueTasks = vi.mocked(api.getIssueTasks);

function buildDetail(): IssueDetail {
  return {
    issue: {
      id: 42,
      project_slug: "acme",
      fingerprint: "fp-1",
      title: "TimeoutError: upstream timed out",
      culprit: "billing.charge_customer",
      display_title: "",
      display_culprit: "",
      custom_title: "",
      level: "error",
      status: "unresolved",
      assignee: null,
      times_seen: 12,
      users_seen: 3,
      first_seen: "2026-09-01T00:00:00Z",
      last_seen: "2026-09-09T00:00:00Z",
      ignore_until: null,
      resolved_in_release: null
    },
    environments: [],
    releases: [],
    tags: [],
    regression: null
  };
}

function Address() {
  return <output aria-label="Address">{useLocation().search}</output>;
}

function renderPage(search = "") {
  return render(
    <MemoryRouter initialEntries={[`/acme/issues/42${search}`]}>
      <Routes>
        <Route path="/:slug/issues/:issueId" element={<IssueDetailPage />} />
      </Routes>
      <Address />
    </MemoryRouter>
  );
}

Element.prototype.hasPointerCapture ??= () => false;
Element.prototype.scrollIntoView ??= () => {};

describe("IssueDetailPage", () => {
  beforeEach(() => {
    getIssue.mockReset();
    recordIssueView.mockReset();
    recordIssueView.mockResolvedValue(undefined);
    getIssueTasks.mockReset();
    getIssueTasks.mockResolvedValue({ links: [], integrations: [] });
  });

  it("records a view once the issue has loaded", async () => {
    getIssue.mockResolvedValue(buildDetail());

    renderPage();

    await screen.findByRole("heading", { name: "TimeoutError: upstream timed out" });
    await waitFor(() => expect(recordIssueView).toHaveBeenCalledExactlyOnceWith(42));
  });

  it("shows no loading panel for an issue without stored events", async () => {
    getIssue.mockResolvedValue(buildDetail());
    vi.mocked(api.listIssueEvents).mockResolvedValueOnce({ events: [], next_cursor: null });

    const { container } = renderPage();

    await screen.findByText("No events");
    await waitFor(() => expect(container.querySelector(".h-64[data-slot=skeleton]")).toBeNull());
  });

  it("asks for the events of the range in the address", async () => {
    getIssue.mockResolvedValue(buildDetail());

    renderPage("?start=2026-09-01T00:00:00.000Z&end=2026-09-08T00:00:00.000Z");

    await screen.findByRole("heading", { name: "TimeoutError: upstream timed out" });
    await waitFor(() =>
      expect(api.listIssueEvents).toHaveBeenLastCalledWith(
        42,
        expect.objectContaining({ start: "2026-09-01T00:00:00.000Z", end: "2026-09-08T00:00:00.000Z" })
      )
    );
  });

  it("drops the linked event from the address once the range changes", async () => {
    getIssue.mockResolvedValue(buildDetail());
    renderPage("?event=old");
    fireEvent.click(await screen.findByRole("button", { name: /All time/ }));

    fireEvent.click(await screen.findByRole("button", { name: "Last 24 hours" }));

    expect(screen.getByLabelText("Address").textContent).toBe("?statsPeriod=24h");
  });

  it("drops the linked event from the address once the environment changes", async () => {
    getIssue.mockResolvedValue({ ...buildDetail(), environments: ["production", "staging"] });
    renderPage("?event=old");

    fireEvent.pointerDown(await screen.findByRole("combobox", { name: "Environment" }), {
      button: 0,
      ctrlKey: false,
      pointerType: "mouse"
    });
    fireEvent.click(await screen.findByRole("option", { name: "staging" }));

    expect(screen.getByLabelText("Address").textContent).toBe("?environment=staging");
  });

  it("shares the event on screen", async () => {
    getIssue.mockResolvedValue(buildDetail());
    vi.mocked(api.listIssueEvents).mockResolvedValueOnce({
      events: [
        {
          event_id: "evt-1",
          timestamp: "2026-09-08T00:00:00Z",
          received_at: "2026-09-08T00:00:01Z",
          level: "error",
          environment: "",
          release: null,
          message: "Card declined"
        }
      ],
      next_cursor: null
    });
    renderPage();
    await within(await screen.findByRole("banner")).findByText("Card declined");

    fireEvent.click(screen.getByRole("button", { name: "Share" }));

    expect(copyToClipboard).toHaveBeenCalledWith(expect.stringContaining("event=evt-1"), "Issue link");
  });

  it("records no view for an issue merged into another", async () => {
    const merged: MergedIssue = { merged_into_id: 7 };
    getIssue.mockResolvedValue(merged);

    renderPage();

    await screen.findByText(/merged/i);
    expect(recordIssueView).not.toHaveBeenCalled();
  });

  it("loads the tasks of an open issue, and none for a merged one", async () => {
    getIssue.mockResolvedValue({ merged_into_id: 7 });
    const { unmount } = renderPage();
    await screen.findByText(/merged/i);
    expect(getIssueTasks).not.toHaveBeenCalled();
    unmount();

    getIssue.mockResolvedValue(buildDetail());
    renderPage();
    expect(await screen.findByRole("button", { name: "Attach task" })).toBeDefined();
    expect(getIssueTasks).toHaveBeenCalledWith(42);
  });
});
