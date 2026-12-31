import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, useLocation } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { SavedFilter } from "@/api";
import { filtersFromSearchParams, searchParamsFromFilters } from "@/lib/issueFilters";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("@/apiClient", () => ({
  api: { listSavedFilters: vi.fn(), createSavedFilter: vi.fn(), deleteSavedFilter: vi.fn() }
}));

import { toast } from "sonner";

import { api } from "@/apiClient";

import { SavedFiltersMenu } from "./SavedFiltersMenu";

const listSavedFilters = vi.mocked(api.listSavedFilters);
const createSavedFilter = vi.mocked(api.createSavedFilter);
const deleteSavedFilter = vi.mocked(api.deleteSavedFilter);

function saved(overrides: Partial<SavedFilter>): SavedFilter {
  return {
    id: 1,
    project_slug: "web",
    name: "Mine",
    query: "assigned=me",
    shared: false,
    mine: true,
    author: { id: 1, name: "Ada" },
    created_at: "2026-12-01T00:00:00Z",
    ...overrides
  };
}

function LocationProbe() {
  return <output data-testid="search">{useLocation().search}</output>;
}

function renderMenu(slug: string | null, search = "") {
  render(
    <MemoryRouter initialEntries={[`/web/issues${search}`]}>
      <SavedFiltersMenu slug={slug} filters={filtersFromSearchParams(new URLSearchParams(search))} />
      <LocationProbe />
    </MemoryRouter>
  );
}

function pointerClick(element: Element) {
  const pointer = { button: 0, ctrlKey: false, pointerType: "mouse", pointerId: 1 };
  fireEvent.pointerMove(element, pointer);
  fireEvent.pointerDown(element, pointer);
  fireEvent.mouseDown(element, { button: 0 });
  fireEvent.pointerUp(element, pointer);
  fireEvent.mouseUp(element, { button: 0 });
  fireEvent.click(element, { button: 0 });
}

function openMenu() {
  fireEvent.pointerDown(screen.getByRole("button", { name: /Saved filters/ }), { button: 0, ctrlKey: false, pointerType: "mouse" });
}

describe("SavedFiltersMenu", () => {
  beforeEach(() => {
    listSavedFilters.mockReset();
    createSavedFilter.mockReset();
    deleteSavedFilter.mockReset();
  });

  it("applies a saved filter by replacing the list's query string", async () => {
    listSavedFilters.mockResolvedValue([saved({ id: 2, name: "Team triage", query: "level=error&q=checkout", shared: true, mine: false })]);
    renderMenu("web");
    await waitFor(() => expect(listSavedFilters).toHaveBeenCalledWith("web"));

    openMenu();
    fireEvent.click(await screen.findByRole("menuitem", { name: /Team triage/ }));

    expect(screen.getByTestId("search").textContent).toBe("?level=error&q=checkout");
  });

  it("offers delete only on the viewer's own filters", async () => {
    listSavedFilters.mockResolvedValue([
      saved({ id: 1, name: "Mine" }),
      saved({ id: 2, name: "Team", shared: true, mine: false, author: { id: 9, name: "Bob" } })
    ]);
    deleteSavedFilter.mockResolvedValue();
    renderMenu("web");
    openMenu();

    await screen.findByRole("menuitem", { name: /Team/ });
    expect(screen.queryByRole("menuitem", { name: "Delete Team" })).toBeNull();
    pointerClick(screen.getByRole("menuitem", { name: "Delete Mine" }));

    await waitFor(() => expect(deleteSavedFilter).toHaveBeenCalledWith(1));
    expect(screen.getByTestId("search").textContent).toBe("");
  });

  it("deletes with the keyboard", async () => {
    listSavedFilters.mockResolvedValue([saved({ id: 1, name: "Mine" })]);
    deleteSavedFilter.mockResolvedValue();
    renderMenu("web");
    openMenu();

    const remove = await screen.findByRole("menuitem", { name: "Delete Mine" });
    remove.focus();
    fireEvent.keyDown(remove, { key: "Enter" });

    await waitFor(() => expect(deleteSavedFilter).toHaveBeenCalledWith(1));
    expect(screen.getByTestId("search").textContent).toBe("");
  });

  it("brings a deleted filter back as it was with Undo", async () => {
    listSavedFilters.mockResolvedValue([saved({ id: 1, name: "Mine", query: "level=error", shared: true })]);
    deleteSavedFilter.mockResolvedValue();
    createSavedFilter.mockResolvedValue(saved({ id: 5 }));
    renderMenu("web");
    openMenu();
    pointerClick(await screen.findByRole("menuitem", { name: "Delete Mine" }));
    await waitFor(() => expect(toast.success).toHaveBeenCalled());

    const options = vi.mocked(toast.success).mock.lastCall?.[1] as unknown as { action: { onClick: () => void } };
    options.action.onClick();

    await waitFor(() => expect(createSavedFilter).toHaveBeenCalledWith("web", { name: "Mine", query: "level=error", shared: true }));
  });

  it("saves the current filters under a name, shared when asked", async () => {
    listSavedFilters.mockResolvedValue([]);
    createSavedFilter.mockResolvedValue(saved({ name: "Errors" }));
    renderMenu("web", "?level=error");
    openMenu();

    fireEvent.click(await screen.findByRole("menuitem", { name: "Save current filters…" }));
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: " Errors " } });
    fireEvent.click(screen.getByLabelText("Share with everyone who can see this project"));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    const expectedQuery = searchParamsFromFilters(filtersFromSearchParams(new URLSearchParams("level=error"))).toString();
    expect(expectedQuery).toContain("level=error");
    await waitFor(() => expect(createSavedFilter).toHaveBeenCalledWith("web", { name: "Errors", query: expectedQuery, shared: true }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("offers no sharing for the every-project list and shows a refusal in the dialog", async () => {
    listSavedFilters.mockResolvedValue([]);
    createSavedFilter.mockRejectedValue(new Error("you already have a saved filter with this name here"));
    renderMenu(null);
    openMenu();

    fireEvent.click(await screen.findByRole("menuitem", { name: "Save current filters…" }));
    expect(screen.queryByLabelText("Share with everyone who can see this project")).toBeNull();
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Mine" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    expect(await screen.findByRole("alert")).toBeDefined();
    expect(createSavedFilter.mock.calls[0][1].shared).toBe(false);
    expect(screen.getByRole("dialog")).toBeDefined();
  });
});
