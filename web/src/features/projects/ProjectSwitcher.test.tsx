import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter, useLocation } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";

const listed = vi.hoisted(() => ({ projects: [] as Array<{ id: number; slug: string; name: string }> }));

vi.mock("@/features/projects/ProjectsProvider", () => ({
  useProjects: () => ({ state: { status: "ready", projects: listed.projects }, reload: vi.fn() })
}));

const signedIn = vi.hoisted(() => ({ role: "owner" as "owner" | "member" }));

vi.mock("@/features/auth/SessionProvider", () => ({
  useSession: () => ({
    session: { state: "authenticated", user: { id: 1, name: "Ada", email: "ada@example.com", role: signedIn.role } }
  })
}));

import { projectSlugFromPath } from "@/lib/projectSlug";

import { ProjectSwitcher } from "./ProjectSwitcher";

Element.prototype.scrollIntoView ??= () => {};

function Address() {
  return <output>{useLocation().pathname}</output>;
}

function openSwitcher(projects: typeof listed.projects, address = "/issues") {
  listed.projects = projects;
  render(
    <MemoryRouter initialEntries={[address]}>
      <ProjectSwitcher scope={projectSlugFromPath(address)} />
      <Address />
    </MemoryRouter>
  );
  fireEvent.click(screen.getByRole("combobox", { name: "Switch project" }));
}

describe("project switcher", () => {
  const twins = [
    { id: 1, slug: "android-prod", name: "Android" },
    { id: 2, slug: "android-beta", name: "Android" }
  ];

  it("opens the same settings section in another project", () => {
    openSwitcher(twins, "/android-prod/settings/filters");
    fireEvent.click(screen.getByText("android-beta"));
    expect(screen.getByRole("status").textContent).toBe("/android-beta/settings/filters");
  });

  it("leaves the project for every project's issues", () => {
    openSwitcher(twins, "/android-prod/settings/filters");
    fireEvent.click(screen.getByRole("option", { name: "All projects" }));
    expect(screen.getByRole("status").textContent).toBe("/issues");
  });

  it("offers no all-projects choice when there is only one", () => {
    openSwitcher([twins[0]], "/android-prod/issues");
    expect(screen.queryByRole("option", { name: "All projects" })).toBeNull();
  });

  it("names the open project by slug too when another shares its name", () => {
    openSwitcher(twins, "/android-prod/issues");
    expect(screen.getByRole("combobox", { name: "Switch project" }).textContent).toBe("Androidandroid-prod");
  });

  it("offers a new project to an owner only", () => {
    openSwitcher(twins);
    fireEvent.click(screen.getByRole("option", { name: "New project" }));
    expect(screen.getByRole("dialog", { name: "New project" })).toBeDefined();
  });

  it("offers a member no new project", () => {
    signedIn.role = "member";
    openSwitcher(twins);
    expect(screen.queryByRole("option", { name: "New project" })).toBeNull();
    signedIn.role = "owner";
  });

  it("lists unique names without slugs", () => {
    openSwitcher([
      { id: 1, slug: "android-prod", name: "Android" },
      { id: 2, slug: "web", name: "Web" }
    ]);
    expect(screen.getByRole("option", { name: "Android" })).toBeDefined();
    expect(screen.getByRole("option", { name: "Web" })).toBeDefined();
    expect(screen.queryByText("android-prod")).toBeNull();
    expect(screen.queryByText("web")).toBeNull();
  });

  it("shows the slug only for projects that share a name", () => {
    openSwitcher([
      { id: 1, slug: "android-prod", name: "Android" },
      { id: 2, slug: "android-beta", name: "Android" },
      { id: 3, slug: "web", name: "Web" }
    ]);
    expect(screen.getByText("android-prod")).toBeDefined();
    expect(screen.getByText("android-beta")).toBeDefined();
    expect(screen.queryByText("web")).toBeNull();
  });

  it("finds a project by its slug", () => {
    openSwitcher([
      { id: 1, slug: "android-prod", name: "Android" },
      { id: 2, slug: "web", name: "Web" }
    ]);
    fireEvent.change(screen.getByPlaceholderText("Find project…"), { target: { value: "android-prod" } });
    expect(screen.getByRole("option", { name: "Android" })).toBeDefined();
    expect(screen.queryByRole("option", { name: "Web" })).toBeNull();
  });
});
