import { render, screen, within } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";

import type { Project } from "@/api";

const projects: Project[] = [
  {
    id: 1,
    slug: "shop",
    name: "Shop",
    platform: "javascript",
    source_link_template: "",
    source_stack_root: "",
    source_root: "", allowed_domains: [], event_rate_limit_per_minute: null,
    created_at: "2026-09-01T00:00:00Z"
  }
];

vi.mock("@/features/projects/ProjectsProvider", () => ({
  useProjects: () => ({ state: { status: "ready", projects }, reload: vi.fn() })
}));

vi.mock("@/features/auth/SessionProvider", () => ({
  useSession: () => ({
    session: { state: "authenticated", user: { id: 1, name: "Ada", role: "member", email: "ada@example.com" } },
    signOut: vi.fn()
  })
}));

import { ProjectSettingsLayout } from "./ProjectSettingsLayout";

function renderAt(path: string) {
  render(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="/:slug/settings" element={<ProjectSettingsLayout />}>
          <Route path="keys" element={<p>Keys screen</p>} />
        </Route>
      </Routes>
    </MemoryRouter>
  );
}

describe("ProjectSettingsLayout", () => {
  it("lists the project's settings beside the open screen and marks it current", () => {
    renderAt("/shop/settings/keys");

    const nav = screen.getByRole("navigation", { name: "Project settings" });
    expect(within(nav).getByRole("link", { name: "SDK setup & keys" }).getAttribute("aria-current")).toBe("page");
    expect(within(nav).getByRole("link", { name: "General" }).getAttribute("href")).toBe("/shop/settings/general");
    expect(screen.getByText("Keys screen")).toBeDefined();
  });

  it("offers no settings links for a project that does not exist", () => {
    renderAt("/bogus/settings/keys");

    expect(screen.queryByRole("navigation", { name: "Project settings" })).toBeNull();
    expect(screen.getByText("Keys screen")).toBeDefined();
  });
});
