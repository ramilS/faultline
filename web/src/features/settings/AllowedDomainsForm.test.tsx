import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/apiClient", () => ({
  api: { updateAllowedDomains: vi.fn() }
}));

import { ApiError, type Project } from "@/api";
import { api } from "@/apiClient";

import { AllowedDomainsForm } from "./AllowedDomainsForm";

const updateAllowedDomains = vi.mocked(api.updateAllowedDomains);

const project: Project = {
  id: 3,
  slug: "shop",
  name: "Shop",
  platform: "javascript",
  source_link_template: "",
  source_stack_root: "",
  source_root: "",
  allowed_domains: ["app.example.com"],
  event_rate_limit_per_minute: null,
  created_at: "2026-07-13T08:00:00Z"
};

describe("AllowedDomainsForm", () => {
  beforeEach(() => {
    updateAllowedDomains.mockReset();
  });

  it("sends one domain per line and shows the server's normalized list", async () => {
    const onSaved = vi.fn();
    updateAllowedDomains.mockResolvedValue({ ...project, allowed_domains: ["app.example.com", "*.example.org"] });
    render(<AllowedDomainsForm project={project} editable onSaved={onSaved} />);

    fireEvent.change(screen.getByLabelText("Domains"), { target: { value: " App.Example.com\n\n*.example.org \n" } });
    fireEvent.click(screen.getByRole("button", { name: "Save allowed domains" }));

    await waitFor(() => expect(updateAllowedDomains).toHaveBeenCalledWith("shop", ["App.Example.com", "*.example.org"]));
    expect(await screen.findByText("Saved.")).toBeDefined();
    expect((screen.getByLabelText("Domains") as HTMLTextAreaElement).value).toBe("app.example.com\n*.example.org");
    expect(onSaved).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ allowed_domains: ["app.example.com", "*.example.org"] }));
  });

  it("shows the server's refusal without claiming the save", async () => {
    updateAllowedDomains.mockRejectedValue(new ApiError(400, 'invalid allowed domain: "*" is not a host name or *.host'));
    render(<AllowedDomainsForm project={project} editable onSaved={vi.fn()} />);

    fireEvent.change(screen.getByLabelText("Domains"), { target: { value: "*" } });
    fireEvent.click(screen.getByRole("button", { name: "Save allowed domains" }));

    expect((await screen.findByRole("alert")).textContent).toContain('"*" is not a host name');
    expect(screen.queryByText("Saved.")).toBeNull();
  });

  it("shows a member the list read-only", () => {
    render(<AllowedDomainsForm project={project} editable={false} onSaved={vi.fn()} />);

    expect(screen.getByLabelText("Domains")).toHaveProperty("disabled", true);
    expect(screen.queryByRole("button", { name: "Save allowed domains" })).toBeNull();
  });
});
