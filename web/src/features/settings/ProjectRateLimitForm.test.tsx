import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/apiClient", () => ({
  api: { updateEventRateLimit: vi.fn() }
}));

import type { Project } from "@/api";
import { api } from "@/apiClient";

import { ProjectRateLimitForm } from "./ProjectRateLimitForm";

const updateEventRateLimit = vi.mocked(api.updateEventRateLimit);

const project: Project = {
  id: 3,
  slug: "shop",
  name: "Shop",
  platform: "javascript",
  source_link_template: "",
  source_stack_root: "",
  source_root: "",
  allowed_domains: [],
  event_rate_limit_per_minute: 600,
  created_at: "2026-07-13T08:00:00Z"
};

function save() {
  fireEvent.click(screen.getByRole("button", { name: "Save rate limit" }));
}

describe("ProjectRateLimitForm", () => {
  beforeEach(() => {
    updateEventRateLimit.mockReset();
  });

  it("saves a new limit and refreshes the shared list", async () => {
    const onSaved = vi.fn();
    updateEventRateLimit.mockResolvedValue({ ...project, event_rate_limit_per_minute: 1200 });
    render(<ProjectRateLimitForm project={project} editable onSaved={onSaved} />);

    expect((screen.getByLabelText("Events per minute") as HTMLInputElement).value).toBe("600");
    fireEvent.change(screen.getByLabelText("Events per minute"), { target: { value: "1200" } });
    save();

    await waitFor(() => expect(updateEventRateLimit).toHaveBeenCalledWith("shop", 1200));
    expect(await screen.findByText("Saved.")).toBeDefined();
    expect(onSaved).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ event_rate_limit_per_minute: 1200 }));
  });

  it("sends null for an emptied field to remove the limit", async () => {
    updateEventRateLimit.mockResolvedValue({ ...project, event_rate_limit_per_minute: null });
    render(<ProjectRateLimitForm project={project} editable onSaved={vi.fn()} />);

    fireEvent.change(screen.getByLabelText("Events per minute"), { target: { value: "" } });
    save();

    await waitFor(() => expect(updateEventRateLimit).toHaveBeenCalledWith("shop", null));
  });

  it("refuses an out-of-range number without calling the server", async () => {
    render(<ProjectRateLimitForm project={project} editable onSaved={vi.fn()} />);

    fireEvent.change(screen.getByLabelText("Events per minute"), { target: { value: "0" } });
    save();

    expect((await screen.findByRole("alert")).textContent).toContain("between 1 and 1,000,000");
    expect(updateEventRateLimit).not.toHaveBeenCalled();
  });

  it("shows a member the limit read-only", () => {
    render(<ProjectRateLimitForm project={project} editable={false} onSaved={vi.fn()} />);

    expect(screen.getByLabelText("Events per minute")).toHaveProperty("disabled", true);
    expect(screen.queryByRole("button", { name: "Save rate limit" })).toBeNull();
  });
});
