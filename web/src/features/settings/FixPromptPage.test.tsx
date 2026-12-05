import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/features/projects/ProjectsProvider", () => ({
  useProjects: () => ({ state: { status: "ready", projects: [{ id: 1, slug: "acme", name: "Acme" }] }, reload: vi.fn() })
}));

vi.mock("@/apiClient", () => ({
  api: { getFixPrompt: vi.fn(), updateFixPrompt: vi.fn(), previewFixPrompt: vi.fn() }
}));

import { ApiError, type FixPromptSettings } from "@/api";
import { api } from "@/apiClient";

import { FixPromptPage } from "./FixPromptPage";

const getFixPrompt = vi.mocked(api.getFixPrompt);
const updateFixPrompt = vi.mocked(api.updateFixPrompt);
const previewFixPrompt = vi.mocked(api.previewFixPrompt);

const defaults: FixPromptSettings = {
  template: "Fix {{title}}",
  default_template: "Fix {{title}}",
  custom: false,
  variables: [{ name: "title", description: "Issue title" }],
  max_template_length: 20
};

function renderPage() {
  return render(
    <MemoryRouter initialEntries={["/acme/settings/fix-prompt"]}>
      <Routes>
        <Route path="/:slug/settings/fix-prompt" element={<FixPromptPage />} />
        <Route path="/:slug/issues/:id" element={<p>Issue page</p>} />
      </Routes>
    </MemoryRouter>
  );
}

async function template(): Promise<HTMLTextAreaElement> {
  return (await screen.findByLabelText("Template")) as HTMLTextAreaElement;
}

describe("FixPromptPage", () => {
  beforeEach(() => {
    getFixPrompt.mockReset();
    updateFixPrompt.mockReset();
    previewFixPrompt.mockReset();
    getFixPrompt.mockResolvedValue(defaults);
  });

  it("shows the template and its variables", async () => {
    renderPage();

    expect((await template()).value).toBe("Fix {{title}}");
    expect(screen.getByText("{{title}}")).toBeDefined();
    expect(screen.getByText("Issue title")).toBeDefined();
    expect((screen.getByRole("button", { name: "Restore default" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("saves an edited template", async () => {
    updateFixPrompt.mockResolvedValue({ ...defaults, template: "Fix {{title}} now", custom: true });
    renderPage();

    fireEvent.change(await template(), { target: { value: "Fix {{title}} now" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    expect(await screen.findByRole("status")).toHaveProperty("textContent", "Saved.");
    expect(updateFixPrompt).toHaveBeenCalledWith("acme", "Fix {{title}} now");
  });

  it("shows the server's reason when a template is refused", async () => {
    updateFixPrompt.mockRejectedValue(new ApiError(400, "invalid template: unknown variable {{secret}}"));
    renderPage();

    fireEvent.change(await template(), { target: { value: "{{secret}}" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    expect(await screen.findByRole("alert")).toHaveProperty("textContent", "invalid template: unknown variable {{secret}}");
  });

  it("restores the default by saving no template", async () => {
    getFixPrompt.mockResolvedValue({ ...defaults, template: "Custom", custom: true });
    updateFixPrompt.mockResolvedValue(defaults);
    renderPage();

    await template();
    fireEvent.click(screen.getByRole("button", { name: "Restore default" }));

    await waitFor(async () => expect((await template()).value).toBe("Fix {{title}}"));
    expect(updateFixPrompt).toHaveBeenCalledWith("acme", null);
  });

  it("blocks saving a template over the size cap", async () => {
    renderPage();

    fireEvent.change(await template(), { target: { value: "x".repeat(21) } });

    expect(screen.getByText("21 / 20")).toBeDefined();
    expect((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("previews the draft against the latest event and links its issue", async () => {
    previewFixPrompt.mockResolvedValue({ prompt: "Fix TypeError: boom", issue_id: 42 });
    renderPage();

    fireEvent.change(await template(), { target: { value: "Fix {{title}}!" } });
    fireEvent.click(screen.getByRole("button", { name: "Preview with latest event" }));

    expect((await screen.findByLabelText("Prompt preview")).textContent).toBe("Fix TypeError: boom");
    expect(previewFixPrompt).toHaveBeenCalledWith("acme", "Fix {{title}}!");
    expect(screen.getByRole("link", { name: "issue 42" }).getAttribute("href")).toBe("/acme/issues/42");
  });

  it("says when there is no event to preview", async () => {
    previewFixPrompt.mockResolvedValue({ prompt: null, issue_id: null });
    renderPage();

    await template();
    fireEvent.click(screen.getByRole("button", { name: "Preview with latest event" }));

    expect(await screen.findByText("This project has no events yet, so there is nothing to preview.")).toBeDefined();
  });
});
