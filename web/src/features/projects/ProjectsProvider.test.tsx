import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

vi.mock("@/apiClient", () => ({ api: { listProjects: vi.fn() } }));

import type { Project } from "@/api";
import { api } from "@/apiClient";

import { ProjectsProvider, useProjects } from "./ProjectsProvider";

const shop = { id: 1, name: "Shop" } as Project;
const billing = { id: 2, name: "Billing" } as Project;

function Names({ stored }: { stored: Project }) {
  const { state, storeProject } = useProjects();
  return (
    <>
      <p>{state.status === "ready" ? state.projects.map((project) => project.name).join() : state.status}</p>
      <button onClick={() => storeProject(stored)}>Store</button>
    </>
  );
}

it.each([
  ["a saved project in place", { ...shop, name: "Storefront" }, "Storefront,Billing"],
  ["a created project at the end", { id: 3, name: "Mobile" } as Project, "Shop,Billing,Mobile"]
])("shows %s without loading the list again", async (_what, stored, names) => {
  vi.mocked(api.listProjects).mockReset().mockResolvedValue([shop, billing]);
  render(
    <ProjectsProvider>
      <Names stored={stored} />
    </ProjectsProvider>
  );
  await screen.findByText("Shop,Billing");

  fireEvent.click(screen.getByRole("button", { name: "Store" }));

  screen.getByText(names);
  expect(api.listProjects).toHaveBeenCalledTimes(1);
});
