import { render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";

import type { Project } from "@/api";

vi.mock("@/apiClient", () => ({
  api: new Proxy({}, { get: () => vi.fn(() => new Promise<never>(() => undefined)) })
}));

const projects: Project[] = [
  {
    id: 1,
    slug: "muslicast-ios",
    name: "Muslicast iOS",
    platform: "apple-ios",
    source_link_template: "",
    source_stack_root: "",
    source_root: "", allowed_domains: [], event_rate_limit_per_minute: null,
    created_at: "2026-09-01T00:00:00Z"
  }
];

vi.mock("@/features/auth/SessionProvider", () => ({
  useSession: () => ({
    session: { state: "authenticated", user: { id: 1, name: "Ada", email: "ada@example.com", role: "member" } }
  })
}));

vi.mock("@/features/projects/ProjectsProvider", () => ({
  useProjects: () => ({ state: { status: "ready", projects }, reload: vi.fn() })
}));

import { AllIssuesPage, IssueStreamPage } from "./IssueStreamPage";

function Address() {
  const { pathname, search } = useLocation();
  return <output>{pathname + search}</output>;
}

describe("IssueStreamPage", () => {
  it("titles the browser tab with the project's name", async () => {
    render(
      <MemoryRouter initialEntries={["/muslicast-ios/issues"]}>
        <Routes>
          <Route path="/:slug/issues" element={<IssueStreamPage />} />
        </Routes>
      </MemoryRouter>
    );

    await waitFor(() => expect(document.title).toBe("Issues · Muslicast iOS · Polundra"));
  });

  it("opens an only project's own list with the filters of the link", () => {
    render(
      <MemoryRouter initialEntries={["/issues?status=resolved"]}>
        <Routes>
          <Route path="/issues" element={<AllIssuesPage />} />
          <Route path="/:slug/issues" element={<Address />} />
        </Routes>
      </MemoryRouter>
    );

    expect(screen.getByRole("status").textContent).toBe("/muslicast-ios/issues?status=resolved");
  });
});
