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

function openShell(address: string) {
  const view = render(
    <MemoryRouter initialEntries={[address]}>
      <AppShell />
    </MemoryRouter>
  );
  return { sidebar: within(screen.getByRole("complementary")), close: view.unmount };
}

type Sidebar = ReturnType<typeof openShell>["sidebar"];

function linksIn(sidebar: Sidebar, navigation: string) {
  return within(sidebar.getByRole("navigation", { name: navigation }))
    .getAllByRole("link")
    .map((link) => link.getAttribute("href"));
}

function chosenProject(sidebar: Sidebar) {
  return sidebar.getByRole("combobox", { name: "Switch project" }).textContent;
}

describe("AppShell", () => {
  beforeEach(() => window.localStorage.clear());

  it("keeps the last opened project chosen on a page that belongs to no project", () => {
    openShell("/shop/issues").close();
    const { sidebar } = openShell("/projects");

    expect(chosenProject(sidebar)).toBe("Shop");
    expect(linksIn(sidebar, "Main")).toEqual(["/shop/issues", "/shop/settings", "/projects", "/settings/assistants"]);
  });

  it("keeps all projects chosen after their issues were opened", () => {
    openShell("/shop/issues").close();
    openShell("/issues").close();
    const { sidebar } = openShell("/projects");

    expect(chosenProject(sidebar)).toBe("All projects");
    expect(linksIn(sidebar, "Main")).toEqual(["/issues", "/projects", "/settings/assistants"]);
  });

  it("chooses the only project before it was ever opened", () => {
    const [shop] = projects.splice(1);
    const { sidebar } = openShell("/projects");
    projects.push(shop);

    expect(chosenProject(sidebar)).toBe("Muslicast iOS");
  });

  it("offers no links to a project that does not exist", () => {
    window.localStorage.setItem("polundra.lastProject", "shop");
    const { sidebar } = openShell("/bogus/settings/keys");

    expect(linksIn(sidebar, "Main")).toEqual(["/issues", "/projects", "/settings/assistants"]);
  });

  it("replaces the main links with the project's sections inside its settings", () => {
    const { sidebar } = openShell("/shop/settings/notifications");

    expect(sidebar.queryByRole("navigation", { name: "Main" })).toBeNull();
    expect(chosenProject(sidebar)).toBe("Shop");
    expect(sidebar.getAllByRole("link", { name: "Notifications" }).map((link) => link.getAttribute("href"))).toEqual([
      "/shop/settings/notifications"
    ]);
    expect(sidebar.getByRole("link", { name: "Notifications" }).getAttribute("aria-current")).toBe("page");
    expect(sidebar.getByRole("link", { name: "Back to issues" }).getAttribute("href")).toBe("/shop/issues");
    expect(screen.getByRole("combobox", { name: "Settings section" }).textContent).toBe("Notifications");
  });

  it("shows the settings of all projects without a project to choose", () => {
    openShell("/shop/issues").close();
    const { sidebar } = openShell("/settings/notifications");

    expect(screen.queryByRole("combobox", { name: "Switch project" })).toBeNull();
    expect(linksIn(sidebar, "Administration")).toEqual([
      "/shop/issues",
      "/settings/users",
      "/settings/groups",
      "/settings/sso",
      "/settings/data-scrubbing",
      "/settings/notifications",
      "/settings/trackers"
    ]);
    expect(sidebar.queryByRole("link", { name: "Administration" })).toBeNull();
  });

  it("keeps administration and the user menu below the main links", () => {
    const { sidebar } = openShell("/issues");

    expect(sidebar.getByRole("link", { name: "Administration" }).getAttribute("href")).toBe("/settings/users");
    expect(sidebar.getByRole("button", { name: /Owner/ })).toBeDefined();
  });
});
