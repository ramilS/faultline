import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

const signedIn = vi.hoisted(() => ({ role: "owner" as "owner" | "member" }));

vi.mock("@/features/projects/ProjectsProvider", () => ({
  useProjects: () => ({
    state: {
      status: "ready",
      projects: [{ id: 1, slug: "acme", name: "Acme", allowed_domains: ["shop.example.com"], event_rate_limit_per_minute: 600 }]
    },
    reload: vi.fn()
  })
}));

vi.mock("@/features/auth/SessionProvider", () => ({
  useSession: () => ({
    session: { state: "authenticated", user: { id: 1, name: "Ada", email: "ada@example.com", role: signedIn.role } }
  })
}));

vi.mock("@/apiClient", () => ({
  api: { getInboundFilters: vi.fn(), updateInboundFilters: vi.fn(), getSpikeProtection: vi.fn(), listKeys: vi.fn() }
}));

import { ApiError, type InboundFilters } from "@/api";
import { api } from "@/apiClient";

import { FiltersPage } from "./FiltersPage";
import { KeysPage } from "./KeysPage";

const getInboundFilters = vi.mocked(api.getInboundFilters);
const updateInboundFilters = vi.mocked(api.updateInboundFilters);
const getSpikeProtection = vi.mocked(api.getSpikeProtection);

// Radix Select opens on pointerdown and probes pointer capture and scrolling
// APIs that jsdom does not implement.
Element.prototype.hasPointerCapture ??= () => false;
Element.prototype.setPointerCapture ??= () => {};
Element.prototype.releasePointerCapture ??= () => {};
const scrollIntoView = vi.fn();
Element.prototype.scrollIntoView = scrollIntoView;

function chooseOption(combobox: string, option: string) {
  fireEvent.pointerDown(screen.getByRole("combobox", { name: combobox }), { button: 0, ctrlKey: false, pointerType: "mouse" });
  fireEvent.click(screen.getByRole("option", { name: option }));
}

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

function renderPage(address = "/acme/settings/filters") {
  return render(
    <MemoryRouter initialEntries={[address]}>
      <Routes>
        <Route path="/:slug/settings/filters" element={<FiltersPage />} />
        <Route path="/:slug/settings/keys" element={<KeysPage />} />
      </Routes>
    </MemoryRouter>
  );
}

describe("FiltersPage", () => {
  beforeEach(() => {
    getInboundFilters.mockReset();
    updateInboundFilters.mockReset();
    getSpikeProtection.mockReset();
    getSpikeProtection.mockReturnValue(new Promise(() => {}));
    scrollIntoView.mockReset();
    signedIn.role = "owner";
  });

  it("shows a member the domains and the limit without asking for what only an owner may read", async () => {
    signedIn.role = "member";
    renderPage();

    expect(screen.getByLabelText("Domains")).toHaveProperty("disabled", true);
    expect(screen.getByLabelText("Events per minute")).toHaveProperty("value", "600");
    expect(screen.queryByRole("region", { name: "Inbound filters" })).toBeNull();
    expect(screen.queryByRole("region", { name: "Spike protection" })).toBeNull();
    expect(screen.queryByRole("link", { name: "mute rules" })).toBeNull();
    expect(getInboundFilters).not.toHaveBeenCalled();
    expect(getSpikeProtection).not.toHaveBeenCalled();
  });

  it("opens spike protection from a link that still points at the keys page", async () => {
    let answer: (filters: InboundFilters) => void = () => {};
    getInboundFilters.mockReturnValue(new Promise((resolve) => (answer = resolve)));
    renderPage("/acme/settings/keys#spike-protection");

    const spikes = await screen.findByRole("region", { name: "Spike protection" });
    expect(scrollIntoView).not.toHaveBeenCalled();
    answer(current);

    await waitFor(() => expect(scrollIntoView).toHaveBeenCalledTimes(1));
    expect(scrollIntoView.mock.contexts[0]).toBe(spikes);
  });

  it("shows the presets, the rules and their drop counts", async () => {
    getInboundFilters.mockResolvedValue(current);
    renderPage();

    const crawlers = await screen.findByRole("checkbox", { name: "Bots, crawlers and headless browsers" });
    expect(crawlers.getAttribute("aria-checked")).toBe("true");
    expect(screen.getByRole("checkbox", { name: "Cross-origin script errors" }).getAttribute("aria-checked")).toBe("false");
    expect(screen.getByText(/1,234 events dropped/)).toBeTruthy();
    expect(screen.getByText("1 event dropped")).toBeTruthy();
    expect(screen.getByText("*-preview")).toBeTruthy();
    expect(screen.queryByLabelText("Rule 1 pattern")).toBeNull();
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
    chooseOption("Rule 2 field", "User agent");
    chooseOption("Rule 2 pattern type", "Regex");
    fireEvent.change(screen.getByLabelText("Rule 2 pattern"), { target: { value: "MSIE" } });
    fireEvent.click(screen.getByRole("button", { name: "Save filters" }));

    expect(await screen.findByRole("status")).toHaveProperty("textContent", "Saved.");
    expect(updateInboundFilters).toHaveBeenCalledWith("acme", {
      presets: ["crawlers", "script_error"],
      rules: [
        { id: "0123456789abcdef", kind: "environment", mode: "glob", pattern: "*-preview" },
        { kind: "user_agent", mode: "regex", pattern: "MSIE" }
      ]
    });
  });

  it("keeps the keyboard on the button that opens and closes a rule", async () => {
    getInboundFilters.mockResolvedValue(current);
    renderPage();
    const toggle = await screen.findByRole("button", { name: "Edit rule 1" });
    toggle.focus();

    fireEvent.click(toggle);
    screen.getByLabelText("Rule 1 pattern");
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Close rule 1" }));

    fireEvent.click(toggle);
    expect(screen.queryByLabelText("Rule 1 pattern")).toBeNull();
  });

  it("removes a rule", async () => {
    getInboundFilters.mockResolvedValue(current);
    updateInboundFilters.mockResolvedValue({ ...current, rules: [] });
    renderPage();

    fireEvent.click(await screen.findByRole("button", { name: "Remove rule 1" }));
    fireEvent.click(screen.getByRole("button", { name: "Save filters" }));

    await waitFor(() => expect(updateInboundFilters).toHaveBeenCalledWith("acme", { presets: ["crawlers"], rules: [] }));
  });

  it("refuses a blank pattern without calling the server", async () => {
    getInboundFilters.mockResolvedValue(current);
    renderPage();

    fireEvent.click(await screen.findByRole("button", { name: "Add rule" }));
    fireEvent.click(screen.getByRole("button", { name: "Save filters" }));

    expect(await screen.findByRole("alert")).toHaveProperty("textContent", "Rule 2: enter a pattern.");
    expect(updateInboundFilters).not.toHaveBeenCalled();
  });

  it("shows the server's refusal", async () => {
    getInboundFilters.mockResolvedValue(current);
    updateInboundFilters.mockRejectedValue(
      new ApiError(400, "invalid inbound filter configuration: rule 1: pattern is not valid RE2")
    );
    renderPage();

    fireEvent.click(await screen.findByRole("button", { name: "Edit rule 1" }));
    fireEvent.change(screen.getByLabelText("Rule 1 pattern"), { target: { value: "(" } });
    fireEvent.click(screen.getByRole("button", { name: "Save filters" }));

    expect((await screen.findByRole("alert")).textContent).toContain("pattern is not valid RE2");
  });
});
