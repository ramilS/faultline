import { fireEvent, render, screen, within } from "@testing-library/react";
import type { ReactElement } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/apiClient";
import { DEFAULT_FILTERS, type StreamFilters, type TagFilter } from "@/lib/issueFilters";

import { IssueFilterBar } from "./IssueFilterBar";
import type { UrlFilterControls } from "./useUrlFilters";

vi.mock("@/apiClient", () => ({
  api: { listTagValues: vi.fn(), listTagKeys: vi.fn() }
}));

// Radix Select opens on pointerdown and probes pointer capture and scrolling
// APIs that jsdom does not implement.
Element.prototype.hasPointerCapture ??= () => false;
Element.prototype.setPointerCapture ??= () => {};
Element.prototype.releasePointerCapture ??= () => {};
Element.prototype.scrollIntoView ??= () => {};

function controlsFor(tags: readonly TagFilter[]): UrlFilterControls {
  const filters: StreamFilters = { ...DEFAULT_FILTERS, tags };
  return {
    filters,
    queryDraft: "",
    setQueryDraft: vi.fn(),
    setStatuses: vi.fn(),
    setLevels: vi.fn(),
    setAssigned: vi.fn(),
    setEnvironments: vi.fn(),
    setReleases: vi.fn(),
    setTags: vi.fn(),
    setSort: vi.fn(),
    setTimeRange: vi.fn(),
    setUnseen: vi.fn(),
    clear: vi.fn()
  };
}

function projectSends(...keys: string[]): void {
  vi.mocked(api.listTagKeys).mockResolvedValue(keys.map((key) => ({ key, value_count: 2, times_seen: 5 })));
}

async function openMoreFilters(): Promise<void> {
  const trigger = await screen.findByRole("combobox", { name: "Add a filter" });
  fireEvent.pointerDown(trigger, { button: 0, ctrlKey: false, pointerType: "mouse" });
}

function renderUnfolded(bar: ReactElement) {
  const view = render(bar);
  const toggle = screen.getByRole("button", { name: /^Filters/ });
  if (toggle.getAttribute("aria-expanded") === "false") {
    fireEvent.click(toggle);
  }
  return view;
}

describe("IssueFilterBar more filters", () => {
  beforeEach(() => {
    vi.mocked(api.listTagKeys).mockReset();
    vi.mocked(api.listTagValues).mockImplementation(async (_slug, key) =>
      key === "device.manufacturer"
        ? [{ value: "samsung", times_seen: 3, first_seen: "2026-11-01T00:00:00Z", last_seen: "2026-11-20T00:00:00Z" }]
        : []
    );
  });

  it("offers only the fields the project sends, grouped by context and own tags", async () => {
    projectSends("tenant", "device", "app.version", "device.manufacturer");
    renderUnfolded(<IssueFilterBar slug="mobile" controls={controlsFor([])} />);

    await openMoreFilters();

    const offered = screen.getAllByRole("group").map((group) => ({
      title: document.getElementById(group.getAttribute("aria-labelledby") ?? "")?.textContent,
      fields: within(group)
        .getAllByRole("option")
        .map((option) => option.textContent)
    }));
    expect(offered).toEqual([
      { title: "Device", fields: ["Manufacturer"] },
      { title: "App", fields: ["App version"] },
      { title: "Tags", fields: ["tenant"] }
    ]);
  });

  it("filters by a value of the picked field and keeps the other tags", async () => {
    projectSends("device.manufacturer");
    const controls = controlsFor([{ key: "os", value: "Android 14" }]);
    renderUnfolded(<IssueFilterBar slug="mobile" controls={controls} />);

    await openMoreFilters();
    fireEvent.keyDown(screen.getByRole("option", { name: "Manufacturer" }), { key: "Enter" });
    fireEvent.click(await screen.findByRole("button", { name: "Manufacturer" }));
    fireEvent.click(await within(screen.getByRole("dialog")).findByText("samsung"));

    expect(controls.setTags).toHaveBeenCalledWith([
      { key: "os", value: "Android 14" },
      { key: "device.manufacturer", value: "samsung" }
    ]);
  });

  it("keeps a picker for a field the URL filters by when the field list fails to load", async () => {
    vi.mocked(api.listTagKeys).mockRejectedValue(new Error("offline"));
    renderUnfolded(<IssueFilterBar slug="mobile" controls={controlsFor([{ key: "app.version", value: "2.4.0" }])} />);

    expect(await screen.findByRole("button", { name: "App version (1)" })).toBeDefined();
    expect(screen.queryByRole("combobox", { name: "Add a filter" })).toBeNull();
  });

  it("keeps the open picker after its last value is removed", async () => {
    projectSends("device.manufacturer");
    const controls = controlsFor([{ key: "device.manufacturer", value: "samsung" }]);
    const { rerender } = renderUnfolded(<IssueFilterBar slug="mobile" controls={controls} />);

    fireEvent.click(await screen.findByRole("button", { name: "Manufacturer (1)" }));
    fireEvent.click(screen.getByRole("button", { name: "Remove manufacturer filter samsung" }));
    rerender(<IssueFilterBar slug="mobile" controls={controlsFor([])} />);

    expect(controls.setTags).toHaveBeenCalledWith([]);
    expect(await within(screen.getByRole("dialog")).findByText("samsung")).toBeDefined();
  });

  it("offers no field pickers across all projects", () => {
    projectSends("device.manufacturer");
    renderUnfolded(<IssueFilterBar slug={null} controls={controlsFor([])} />);

    expect(screen.queryByRole("combobox", { name: "Add a filter" })).toBeNull();
    expect(api.listTagKeys).not.toHaveBeenCalled();
  });
});
