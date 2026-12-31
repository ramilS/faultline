import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

const signedIn = vi.hoisted(() => ({ role: "owner" as "owner" | "member" }));

vi.mock("@/features/projects/ProjectsProvider", () => ({
  useProjects: () => ({ state: { status: "ready", projects: [{ id: 1, slug: "acme", name: "Acme" }] }, reload: vi.fn() })
}));

vi.mock("@/features/auth/SessionProvider", () => ({
  useSession: () => ({
    session: { state: "authenticated", user: { id: 1, name: "Ada", email: "ada@example.com", role: signedIn.role } }
  })
}));

vi.mock("@/apiClient", () => ({
  api: { getDataScrubbing: vi.fn(), updateDataScrubbing: vi.fn(), previewDataScrubbing: vi.fn() }
}));

import { ApiError, type DataScrubbingView } from "@/api";
import { api } from "@/apiClient";

import { DataScrubbingPage } from "./DataScrubbingPage";

const getDataScrubbing = vi.mocked(api.getDataScrubbing);
const updateDataScrubbing = vi.mocked(api.updateDataScrubbing);
const previewDataScrubbing = vi.mocked(api.previewDataScrubbing);

const current: DataScrubbingView = {
  enabled: true,
  extra_fields: ["ssn"],
  safe_fields: [],
  rules: [],
  default_fields: ["password", "token"],
  has_events: true
};

const phoneHidden = {
  scrubbed: '{\n  "phone": "[Filtered]"\n}',
  segments: [
    { text: '{\n  "phone": "', redacted: false },
    { text: "[Filtered]", redacted: true },
    { text: '"\n}', redacted: false }
  ]
};

function renderPage() {
  return render(
    <MemoryRouter initialEntries={["/acme/settings/data-scrubbing"]}>
      <Routes>
        <Route path="/:slug/settings/data-scrubbing" element={<DataScrubbingPage />} />
      </Routes>
    </MemoryRouter>
  );
}

describe("DataScrubbingPage", () => {
  beforeEach(() => {
    signedIn.role = "owner";
    getDataScrubbing.mockReset();
    updateDataScrubbing.mockReset();
    previewDataScrubbing.mockReset();
  });

  it("shows the stored configuration", async () => {
    getDataScrubbing.mockResolvedValue(current);

    renderPage();

    expect(await screen.findByLabelText("Additional sensitive fields")).toHaveProperty("value", "ssn");
    expect(getDataScrubbing).toHaveBeenCalledWith("acme");
  });

  it("saves a rule that runs after the built-ins as one", async () => {
    const later = { name: "Order", pattern: "ord", replacement: "", after_built_ins: true };
    getDataScrubbing.mockResolvedValue({ ...current, rules: [later] });
    updateDataScrubbing.mockImplementation(async (_slug, input) => input);

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Save" }));

    await waitFor(() => expect(updateDataScrubbing).toHaveBeenCalledWith("acme", expect.objectContaining({ rules: [later] })));
  });

  it("names the tab after the project, not its slug", async () => {
    getDataScrubbing.mockResolvedValue(current);
    renderPage();
    await waitFor(() => expect(document.title).toBe("Data scrubbing · Acme · Faultline"));
  });

  it("saves the edited lists as parsed field names", async () => {
    getDataScrubbing.mockResolvedValue(current);
    updateDataScrubbing.mockResolvedValue({ enabled: true, extra_fields: ["ssn", "pin"], safe_fields: ["token"], rules: [] });

    renderPage();
    fireEvent.change(await screen.findByLabelText("Additional sensitive fields"), { target: { value: "ssn\npin" } });
    fireEvent.change(screen.getByLabelText("Safe fields"), { target: { value: "token" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() =>
      expect(updateDataScrubbing).toHaveBeenCalledWith("acme", {
        enabled: true,
        extra_fields: ["ssn", "pin"],
        safe_fields: ["token"],
        rules: []
      })
    );
    expect(await screen.findByText("Saved.")).toBeDefined();
  });

  it("clears Saved. once a field is edited again", async () => {
    getDataScrubbing.mockResolvedValue(current);
    updateDataScrubbing.mockImplementation(async (_slug, input) => input);

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Save" }));
    await screen.findByText("Saved.");
    fireEvent.change(screen.getByLabelText("Safe fields"), { target: { value: "token" } });

    expect(screen.queryByText("Saved.")).toBeNull();
  });

  it("clears Saved. once a rule is edited", async () => {
    getDataScrubbing.mockResolvedValue({ ...current, rules: [{ name: "n", pattern: "p", replacement: "" }] });
    updateDataScrubbing.mockImplementation(async (_slug, input) => input);

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Save" }));
    await screen.findByText("Saved.");
    fireEvent.click(screen.getByRole("button", { name: "Edit rule 1" }));
    fireEvent.change(screen.getByLabelText("Rule 1 pattern"), { target: { value: "q" } });

    expect(screen.queryByText("Saved.")).toBeNull();
  });

  it("saves a rule added from a preset", async () => {
    getDataScrubbing.mockResolvedValue(current);
    updateDataScrubbing.mockImplementation(async (_slug, input) => input);

    renderPage();
    await screen.findByLabelText("Additional sensitive fields");
    fireEvent.click(screen.getByRole("button", { name: "Add rule" }));
    fireEvent.click(screen.getByRole("button", { name: /A known kind of value/ }));
    fireEvent.click(screen.getByRole("button", { name: "Add Telegram bot token" }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() =>
      expect(updateDataScrubbing).toHaveBeenCalledWith("acme", expect.objectContaining({
        rules: [expect.objectContaining({ name: "Telegram bot token", replacement: "bot[Filtered]" })]
      }))
    );
  });

  it("does not call the server for a name over the length limit", async () => {
    getDataScrubbing.mockResolvedValue(current);

    renderPage();
    fireEvent.change(await screen.findByLabelText("Safe fields"), { target: { value: "x".repeat(65) } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    expect((await screen.findByRole("alert")).textContent).toContain("Safe fields");
    expect(updateDataScrubbing).not.toHaveBeenCalled();
  });

  it("does not call the server while a rule has a blank pattern", async () => {
    getDataScrubbing.mockResolvedValue({ ...current, rules: [{ name: "named", pattern: "", replacement: "" }] });

    renderPage();
    await screen.findByLabelText("Additional sensitive fields");
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    expect((await screen.findByRole("alert")).textContent).toContain("Rule 1: pattern is required.");
    expect(updateDataScrubbing).not.toHaveBeenCalled();
  });

  it("shows the server's message when saving fails", async () => {
    getDataScrubbing.mockResolvedValue(current);
    updateDataScrubbing.mockRejectedValue(new ApiError(500, "internal server error"));

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Save" }));

    expect((await screen.findByRole("alert")).textContent).toContain("internal server error");
  });

  it("disables the field lists while scrubbing is switched off", async () => {
    getDataScrubbing.mockResolvedValue(current);

    renderPage();
    const extra = await screen.findByLabelText("Additional sensitive fields");
    expect(extra).toHaveProperty("disabled", false);
    fireEvent.click(screen.getByRole("checkbox", { name: "Scrub sensitive data" }));

    expect(extra).toHaveProperty("disabled", true);
    expect(screen.getByLabelText("Safe fields")).toHaveProperty("disabled", true);
  });

  it("is read-only for a member", async () => {
    signedIn.role = "member";
    getDataScrubbing.mockResolvedValue(current);

    renderPage();

    expect(await screen.findByLabelText("Additional sensitive fields")).toHaveProperty("disabled", true);
    expect(screen.queryByRole("button", { name: "Save" })).toBeNull();
    expect(screen.getByRole("list", { name: "Default sensitive field names" }).textContent).toBe("passwordtoken");
    expect(screen.queryByRole("button", { name: "Add rule" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Use latest event" })).toBeNull();
    expect(screen.queryByRole("link", { name: "Data scrubbing for all projects" })).toBeNull();
  });

  it("opens with the defaults served by the server", async () => {
    getDataScrubbing.mockResolvedValue(current);

    renderPage();

    expect((await screen.findByRole("list", { name: "Default sensitive field names" })).textContent).toBe("passwordtoken");
    expect(screen.getByRole("heading", { name: "Protected by default" })).toBeTruthy();
  });

  it("links the rules for all projects by the name the navigation uses", async () => {
    getDataScrubbing.mockResolvedValue(current);

    renderPage();

    expect((await screen.findByRole("link", { name: "Data scrubbing for all projects" })).getAttribute("href")).toBe("/settings/data-scrubbing");
  });

  it("hides a phone field picked from the dialog and previews the draft without saving", async () => {
    getDataScrubbing.mockResolvedValue(current);
    previewDataScrubbing.mockResolvedValue(phoneHidden);

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Add rule" }));
    fireEvent.click(screen.getByRole("button", { name: /^A field/ }));
    fireEvent.change(screen.getByLabelText("Field name"), { target: { value: "phone" } });
    fireEvent.click(screen.getByRole("button", { name: "Hide this field" }));

    expect(screen.getByLabelText("Additional sensitive fields")).toHaveProperty("value", "ssn\nphone");
    fireEvent.change(screen.getByLabelText("Test sample"), { target: { value: '{"phone":"+1 555 0100"}' } });
    fireEvent.click(screen.getByRole("button", { name: "Preview sample" }));

    expect((await screen.findByLabelText("Result")).querySelector("mark")?.textContent).toBe("[Filtered]");
    expect(previewDataScrubbing).toHaveBeenCalledWith(
      "acme",
      { enabled: true, extra_fields: ["ssn", "phone"], safe_fields: [], rules: [] },
      { sample: '{"phone":"+1 555 0100"}' }
    );
    expect(updateDataScrubbing).not.toHaveBeenCalled();
  });

  it("previews the draft against the latest stored event", async () => {
    getDataScrubbing.mockResolvedValue(current);
    previewDataScrubbing.mockResolvedValue(phoneHidden);

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Use latest event" }));

    await screen.findByLabelText("Result");
    expect(previewDataScrubbing).toHaveBeenCalledWith("acme", expect.objectContaining({ extra_fields: ["ssn"] }), { latest_event: true });
  });

  it("disables the latest event for a project with none", async () => {
    getDataScrubbing.mockResolvedValue({ ...current, has_events: false });

    renderPage();

    expect(await screen.findByRole("button", { name: "Use latest event" })).toHaveProperty("disabled", true);
    expect(screen.getByText("No events yet")).toBeTruthy();
  });

  it("explains an unparsable field list instead of previewing it", async () => {
    getDataScrubbing.mockResolvedValue(current);

    renderPage();
    fireEvent.change(await screen.findByLabelText("Safe fields"), { target: { value: "x".repeat(65) } });
    fireEvent.click(screen.getByRole("button", { name: "Preview sample" }));

    expect((await screen.findByRole("alert")).textContent).toContain("Safe fields");
    expect(previewDataScrubbing).not.toHaveBeenCalled();
  });

  it("keeps the latest-event action after saving", async () => {
    getDataScrubbing.mockResolvedValue(current);
    updateDataScrubbing.mockImplementation(async (_slug, input) => input);

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Save" }));
    await screen.findByText("Saved.");

    expect(screen.getByRole("button", { name: "Use latest event" })).toHaveProperty("disabled", false);
    expect(screen.getByRole("list", { name: "Default sensitive field names" })).toBeTruthy();
  });
});
