import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/features/projects/ProjectsProvider", () => ({
  useProjects: () => ({ state: { status: "ready", projects: [{ id: 1, slug: "acme", name: "Acme" }] }, reload: vi.fn() })
}));

vi.mock("@/apiClient", () => ({
  api: { getInboundFilters: vi.fn(), updateInboundFilters: vi.fn() }
}));

import { ApiError, type InboundFilters } from "@/api";
import { api } from "@/apiClient";

import { InboundFiltersPage } from "./InboundFiltersPage";

const getInboundFilters = vi.mocked(api.getInboundFilters);
const updateInboundFilters = vi.mocked(api.updateInboundFilters);

const current: InboundFilters = {
  presets: [
    {
      id: "script_error",
      name: "Cross-origin script errors",
      description: "Script error without a stack.",
      enabled: false,
      dropped: 0,
      last_dropped_at: null
    },
    {
      id: "crawlers",
      name: "Bots, crawlers and headless browsers",
      description: "Known crawlers.",
      enabled: true,
      dropped: 1234,
      last_dropped_at: "2026-12-05T10:00:00Z"
    }
  ],
  rules: [{ id: "0123456789abcdef", kind: "environment", mode: "glob", pattern: "*-preview", dropped: 1, last_dropped_at: "2026-12-05T10:00:00Z" }]
};

function renderPage() {
  return render(
    <MemoryRouter initialEntries={["/acme/settings/inbound-filters"]}>
      <Routes>
        <Route path="/:slug/settings/inbound-filters" element={<InboundFiltersPage />} />
      </Routes>
    </MemoryRouter>
  );
}

describe("InboundFiltersPage", () => {
  beforeEach(() => {
    getInboundFilters.mockReset();
    updateInboundFilters.mockReset();
  });

  it("shows the presets, the rules and their drop counts", async () => {
    getInboundFilters.mockResolvedValue(current);
    renderPage();

    const crawlers = await screen.findByRole("checkbox", { name: "Bots, crawlers and headless browsers" });
    expect(crawlers.getAttribute("aria-checked")).toBe("true");
    expect(screen.getByRole("checkbox", { name: "Cross-origin script errors" }).getAttribute("aria-checked")).toBe("false");
    expect(screen.getByText(/1,234 events dropped/)).toBeTruthy();
    expect(screen.getByText("1 event dropped")).toBeTruthy();
    expect(screen.getByLabelText("Rule 1 pattern")).toHaveProperty("value", "*-preview");
    expect(getInboundFilters).toHaveBeenCalledWith("acme");
  });

  it("saves toggled presets, kept rules by id and new rules without one", async () => {
    getInboundFilters.mockResolvedValue(current);
    updateInboundFilters.mockResolvedValue({
      ...current,
      rules: [...current.rules, { id: "fedcba9876543210", kind: "user_agent", mode: "regex", pattern: "MSIE", dropped: 0, last_dropped_at: null }]
    });
    renderPage();

    fireEvent.click(await screen.findByRole("checkbox", { name: "Cross-origin script errors" }));
    fireEvent.click(screen.getByRole("button", { name: "Add rule" }));
    fireEvent.change(screen.getByLabelText("Rule 2 field"), { target: { value: "user_agent" } });
    fireEvent.change(screen.getByLabelText("Rule 2 pattern type"), { target: { value: "regex" } });
    fireEvent.change(screen.getByLabelText("Rule 2 pattern"), { target: { value: "MSIE" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    expect(await screen.findByRole("status")).toHaveProperty("textContent", "Saved.");
    expect(updateInboundFilters).toHaveBeenCalledWith("acme", {
      presets: ["crawlers", "script_error"],
      rules: [
        { id: "0123456789abcdef", kind: "environment", mode: "glob", pattern: "*-preview" },
        { kind: "user_agent", mode: "regex", pattern: "MSIE" }
      ]
    });
  });

  it("removes a rule", async () => {
    getInboundFilters.mockResolvedValue(current);
    updateInboundFilters.mockResolvedValue({ ...current, rules: [] });
    renderPage();

    fireEvent.click(await screen.findByRole("button", { name: "Remove rule 1" }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(updateInboundFilters).toHaveBeenCalledWith("acme", { presets: ["crawlers"], rules: [] }));
  });

  it("refuses a blank pattern without calling the server", async () => {
    getInboundFilters.mockResolvedValue(current);
    renderPage();

    fireEvent.click(await screen.findByRole("button", { name: "Add rule" }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    expect(await screen.findByRole("alert")).toHaveProperty("textContent", "Rule 2: enter a pattern.");
    expect(updateInboundFilters).not.toHaveBeenCalled();
  });

  it("shows the server's refusal", async () => {
    getInboundFilters.mockResolvedValue(current);
    updateInboundFilters.mockRejectedValue(
      new ApiError(400, "invalid inbound filter configuration: rule 1: pattern is not valid RE2")
    );
    renderPage();

    fireEvent.change(await screen.findByLabelText("Rule 1 pattern"), { target: { value: "(" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    expect((await screen.findByRole("alert")).textContent).toContain("pattern is not valid RE2");
  });
});
