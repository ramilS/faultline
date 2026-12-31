import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { Link, MemoryRouter, Route, Routes } from "react-router-dom";
import { expect, it, vi } from "vitest";

const pending = () => new Promise<never>(() => undefined);

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("@/apiClient", () => ({
  api: new Proxy(
    { listSavedFilters: vi.fn(), createSavedFilter: vi.fn(), deleteSavedFilter: vi.fn() },
    { get: (target, key: string) => (key in target ? target[key as keyof typeof target] : vi.fn(pending)) }
  )
}));
vi.mock("@/features/auth/SessionProvider", () => ({
  useSession: () => ({ session: { state: "authenticated", user: { id: 1, name: "Ada", email: "a@example.com", role: "member" } } })
}));
vi.mock("@/features/projects/ProjectsProvider", () => ({
  useProjects: () => ({ state: { status: "ready", projects: [] }, reload: vi.fn() })
}));

import { toast } from "sonner";

import type { SavedFilter } from "@/api";
import { api } from "@/apiClient";

import { IssueStreamPage } from "./IssueStreamPage";

function openMenu() {
  fireEvent.pointerDown(screen.getByRole("button", { name: /Saved filters/ }), { button: 0, ctrlKey: false, pointerType: "mouse" });
}

it("keeps another project's filters out of the menu when Undo is pressed after a switch", async () => {
  vi.mocked(api.listSavedFilters).mockImplementation(async (slug) => [
    {
      id: slug === "shop" ? 1 : 2,
      project_slug: slug,
      name: `${slug} filter`,
      query: "",
      shared: false,
      mine: true,
      author: { id: 1, name: "Ada" },
      created_at: "2026-12-01T00:00:00Z"
    } as SavedFilter
  ]);
  vi.mocked(api.deleteSavedFilter).mockResolvedValue();
  vi.mocked(api.createSavedFilter).mockResolvedValue({} as SavedFilter);
  render(
    <MemoryRouter initialEntries={["/shop/issues"]}>
      <Link to="/billing/issues">Billing</Link>
      <Routes>
        <Route path="/:slug/issues" element={<IssueStreamPage />} />
      </Routes>
    </MemoryRouter>
  );
  openMenu();
  const remove = await screen.findByRole("menuitem", { name: "Delete shop filter" });
  remove.focus();
  fireEvent.keyDown(remove, { key: "Enter" });
  await waitFor(() => expect(toast.success).toHaveBeenCalled());
  fireEvent.click(screen.getByText("Billing"));
  await waitFor(() => expect(api.listSavedFilters).toHaveBeenLastCalledWith("billing"));

  const options = vi.mocked(toast.success).mock.lastCall?.[1] as unknown as { action: { onClick: () => void } };
  options.action.onClick();
  await waitFor(() => expect(api.createSavedFilter).toHaveBeenCalledWith("shop", expect.anything()));
  await new Promise((resolve) => setTimeout(resolve, 0));

  openMenu();
  await screen.findByRole("menuitem", { name: "billing filter" });
  expect(screen.queryByRole("menuitem", { name: "shop filter" })).toBeNull();
});
