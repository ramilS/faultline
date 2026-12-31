import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/features/projects/ProjectsProvider", () => ({
  useProjects: () => ({ state: { status: "ready", projects: [{ id: 1, slug: "shop", name: "Shop" }] }, reload: vi.fn() })
}));
vi.mock("@/apiClient", () => ({
  api: {
    listTrackerIntegrations: vi.fn(),
    createTrackerIntegration: vi.fn(),
    updateTrackerIntegration: vi.fn(),
    deleteTrackerIntegration: vi.fn(),
    previewTrackerIntegration: vi.fn(),
    listProjects: vi.fn()
  }
}));

import { ApiError, type Project, type TrackerIntegration } from "@/api";
import { api } from "@/apiClient";

import { InstanceTrackersPage, TrackersPage } from "./TrackersPage";

const list = vi.mocked(api.listTrackerIntegrations);
const create = vi.mocked(api.createTrackerIntegration);
const update = vi.mocked(api.updateTrackerIntegration);
const remove = vi.mocked(api.deleteTrackerIntegration);
const preview = vi.mocked(api.previewTrackerIntegration);
const listProjects = vi.mocked(api.listProjects);

Element.prototype.hasPointerCapture ??= () => false;
Element.prototype.setPointerCapture ??= () => {};
Element.prototype.releasePointerCapture ??= () => {};
Element.prototype.scrollIntoView ??= () => {};

const board: TrackerIntegration = {
  id: 5,
  name: "Board",
  kind: "http",
  target: "https://tracker.example.com/api",
  has_secret: true,
  header_names: ["X-Team"],
  body_template: "",
  settings: { method: "POST", id_pointer: "/id", url_pointer: "/url", icon: { name: "zap" } },
  enabled: false,
  all_projects: false,
  projects: [],
  created_at: "2026-12-01T00:00:00Z"
};

function renderPage() {
  render(
    <MemoryRouter initialEntries={["/shop/settings/trackers"]}>
      <Routes>
        <Route path="/:slug/settings/trackers" element={<TrackersPage />} />
      </Routes>
    </MemoryRouter>
  );
}

function chooseOption(combobox: string, option: string) {
  fireEvent.pointerDown(screen.getByRole("combobox", { name: combobox }), { button: 0, ctrlKey: false, pointerType: "mouse" });
  fireEvent.click(screen.getByRole("option", { name: option }));
}

function type(label: string, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
}

describe("TrackersPage", () => {
  beforeEach(() => {
    for (const mock of [list, create, update, remove, preview, listProjects]) {
      mock.mockReset();
    }
  });

  it("creates the first tracker and shows only the fields of the chosen type", async () => {
    list.mockResolvedValue([]);
    create.mockRejectedValueOnce(new ApiError(409, "another tracker integration already has this name"));
    create.mockResolvedValueOnce(board);

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "New tracker" }));
    expect(screen.getByLabelText("Team key")).toBeDefined();
    chooseOption("Type", "Jira Cloud");
    expect(screen.queryByLabelText("Team key")).toBeNull();
    expect(screen.getByText(/Jira Data Center and Server are not supported/)).toBeDefined();
    fireEvent.click(screen.getByRole("button", { name: "Add tracker" }));
    expect(screen.getByText("Give the tracker a name.")).toBeDefined();
    expect(create).not.toHaveBeenCalled();

    type("Name", "Jira");
    type("Site URL", "https://acme.atlassian.net");
    type("Account email", "bot@example.com");
    type("Project key", "SHOP");
    type("API token", "tok");
    type("Labels (optional)", "bug, faultline");
    fireEvent.click(screen.getByRole("button", { name: "Add tracker" }));
    expect(await screen.findByText("another tracker integration already has this name")).toBeDefined();
    fireEvent.click(screen.getByRole("button", { name: "Add tracker" }));

    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(create).toHaveBeenLastCalledWith("shop", {
      name: "Jira",
      kind: "jira",
      target: "https://acme.atlassian.net",
      secret: "tok",
      enabled: true,
      settings: { email: "bot@example.com", project: "SHOP", issue_type: "Task", labels: ["bug", "faultline"] }
    });
  });

  it("shows the trackers for all projects that serve this one instead of claiming there are none", async () => {
    const shared = { ...board, enabled: true };
    list.mockImplementation(async (slug) =>
      slug === null
        ? [
            { ...shared, id: 6, name: "Company board", all_projects: true },
            { ...shared, id: 7, name: "Billing board", projects: ["billing"] },
            { ...shared, id: 8, name: "Switched off", all_projects: true, enabled: false }
          ]
        : []
    );

    renderPage();

    const section = await screen.findByRole("region", { name: "Also active here, set up in Issue trackers for all projects" });
    expect(within(section).getByText("Company board")).toBeDefined();
    expect(screen.queryByText("Billing board")).toBeNull();
    expect(screen.queryByText("Switched off")).toBeNull();
    expect(screen.queryByText("No issue trackers yet")).toBeNull();
    expect(within(section).getByRole("link").getAttribute("href")).toBe("/settings/trackers");
    expect(screen.getByRole("button", { name: "New tracker" })).toBeDefined();
  });

  it("edits a custom tracker without showing or losing its token, headers and icon", async () => {
    list.mockResolvedValue([board]);
    update.mockResolvedValue(board);

    renderPage();
    expect(await screen.findByText("Off")).toBeDefined();
    expect(screen.getByText("POST https://tracker.example.com/api")).toBeDefined();
    fireEvent.click(screen.getByRole("button", { name: "Edit Board" }));

    expect(screen.getByRole<HTMLButtonElement>("combobox", { name: "Type" }).disabled).toBe(true);
    expect(screen.getByLabelText<HTMLInputElement>("Token (optional)").value).toBe("");
    expect(screen.getByText("Leave blank to keep the current one.")).toBeDefined();
    expect(screen.getByRole("combobox", { name: "Icon" }).textContent).toContain("zap (shown as a ticket)");
    fireEvent.click(screen.getByRole("checkbox", { name: "Enabled" }));
    fireEvent.click(screen.getByRole("button", { name: "Save tracker" }));

    await waitFor(() => expect(update).toHaveBeenCalled());
    const [slug, id, input] = update.mock.calls[0];
    expect([slug, id, input.enabled, input.headers, input.settings.icon]).toEqual(["shop", 5, true, [{ name: "X-Team", value: null }], { name: "zap" }]);
    expect("secret" in input).toBe(false);
  });

  it("previews the request of a saved tracker", async () => {
    list.mockResolvedValue([board]);
    preview.mockResolvedValue({ method: "POST", url: board.target, body: '{"title":"Boom"}' });

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Preview the request to Board" }));

    const dialog = await screen.findByRole("dialog", { name: "Request to Board" });
    expect(dialog.textContent).toContain("Nothing is sent.");
    expect((await within(dialog).findByLabelText("Request body")).textContent).toContain('"title": "Boom"');
    expect(preview).toHaveBeenCalledWith("shop", 5);
  });

  it("deletes a tracker after a confirmation", async () => {
    list.mockResolvedValue([board]);
    remove.mockResolvedValue(undefined);

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Delete Board" }));
    expect(remove).not.toHaveBeenCalled();
    fireEvent.click(await screen.findByRole("button", { name: "Delete tracker" }));

    await waitFor(() => expect(remove).toHaveBeenCalledWith("shop", 5));
  });

  it("lets an instance tracker serve chosen projects", async () => {
    list.mockResolvedValue([{ ...board, all_projects: true }]);
    create.mockResolvedValue(board);
    listProjects.mockResolvedValue([{ id: 1, slug: "shop", name: "Shop" } as Project]);

    render(
      <MemoryRouter>
        <InstanceTrackersPage />
      </MemoryRouter>
    );
    expect(await screen.findByText("All projects")).toBeDefined();
    expect(list).toHaveBeenCalledWith(null);
    fireEvent.click(screen.getByRole("button", { name: "New tracker" }));
    type("Name", "Linear");
    type("Team key", "ENG");
    type("API key", "tok");
    fireEvent.click(screen.getByRole("checkbox", { name: "All projects, including ones created later" }));
    fireEvent.click(await screen.findByRole("checkbox", { name: "Shop" }));
    fireEvent.click(screen.getByRole("button", { name: "Add tracker" }));

    await waitFor(() => expect(create).toHaveBeenCalledWith(null, expect.objectContaining({ all_projects: false, projects: ["shop"] })));
  });
});
