import { render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { Project } from "@/api";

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
projects.push({ ...projects[0], id: 2, slug: "shop", name: "Shop" });

vi.mock("@/features/projects/ProjectsProvider", () => ({
  useProjects: () => ({ state: { status: "ready", projects }, reload: vi.fn() })
}));

vi.mock("@/features/auth/SessionProvider", () => ({
  useSession: () => ({
    session: { state: "authenticated", user: { id: 1, name: "Owner", role: "owner", email: "owner@example.com" } },
    signOut: vi.fn()
  })
}));

vi.mock("@/features/theme/ThemeProvider", () => ({
  useTheme: () => ({ preference: "light", resolved: "light", setPreference: vi.fn() })
}));

import { AppShell } from "./AppShell";

describe("AppShell", () => {
  beforeEach(() => window.localStorage.clear());

  it("keeps the last opened project's links on a page that belongs to no project", () => {
    const opened = render(
      <MemoryRouter initialEntries={["/shop/issues"]}>
        <AppShell />
      </MemoryRouter>
    );
    opened.unmount();
    render(
      <MemoryRouter initialEntries={["/settings/users"]}>
        <AppShell />
      </MemoryRouter>
    );

    const nav = within(screen.getByRole("navigation", { name: "Main" }));
    expect(nav.getByRole("link", { name: "Settings" }).getAttribute("href")).toBe("/shop/settings");
    expect(screen.getByRole("combobox", { name: "Switch project" }).textContent).toBe("All projects");
  });

  it.each([
    ["before any project was opened", "/issues"],
    ["for a project that does not exist", "/bogus/issues", "shop"]
  ])("offers no project links %s", (_, address, lastProject = "") => {
    window.localStorage.setItem("faultline.lastProject", lastProject);
    render(
      <MemoryRouter initialEntries={[address]}>
        <AppShell />
      </MemoryRouter>
    );

    const nav = within(screen.getByRole("navigation", { name: "Main" }));
    expect(nav.queryByRole("link", { name: "Settings" })).toBeNull();
  });

  it("heads the project's navigation with its name, not its slug", () => {
    render(
      <MemoryRouter initialEntries={["/muslicast-ios/issues"]}>
        <AppShell />
      </MemoryRouter>
    );

    const nav = screen.getByRole("navigation", { name: "Main" });
    expect(within(nav).getByText("Muslicast iOS")).toBeDefined();
    expect(within(nav).queryByText("muslicast-ios")).toBeNull();
  });

  it("keeps the account link out of the sidebar and puts it behind the user menu", () => {
    render(
      <MemoryRouter initialEntries={["/issues"]}>
        <AppShell />
      </MemoryRouter>
    );

    const nav = screen.getByRole("navigation", { name: "Main" });
    expect(within(nav).queryByRole("link", { name: "Account" })).toBeNull();
    expect(screen.getByRole("button", { name: /Owner/ })).toBeDefined();
  });

  it("separates who has access from the settings of all projects", () => {
    render(
      <MemoryRouter initialEntries={["/issues"]}>
        <AppShell />
      </MemoryRouter>
    );

    const nav = screen.getByRole("navigation", { name: "Main" });
    const heading = within(nav).getByText("Administration");
    const group = within(heading.parentElement ?? nav);
    expect(group.getByRole("link", { name: "Users" }).getAttribute("href")).toBe("/settings/users");
    expect(group.queryByRole("link", { name: "Data scrubbing" })).toBeNull();
    const shared = within(within(nav).getByText("For all projects").parentElement ?? nav);
    expect(shared.getByRole("link", { name: "Data scrubbing" }).getAttribute("href")).toBe("/settings/data-scrubbing");
  });
});
