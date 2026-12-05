import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/apiClient", () => ({
  api: { deleteIssues: vi.fn(), deleteMatchingIssues: vi.fn() }
}));

import { ApiError } from "@/api";
import { api } from "@/apiClient";

import { DeleteIssuesDialog } from "./DeleteIssuesDialog";

function renderDialog(onDeleted = vi.fn()) {
  render(
    <DeleteIssuesDialog
      deletion={{ kind: "selected", ids: [3, 4] }}
      alternative={{
        deletion: { kind: "matching", slug: "web", filters: { statuses: ["unresolved"] } },
        label: "Delete every matching issue"
      }}
      onClose={() => {}}
      onDeleted={onDeleted}
    />
  );
  return { onDeleted };
}

describe("DeleteIssuesDialog", () => {
  beforeEach(() => {
    vi.mocked(api.deleteIssues).mockReset();
    vi.mocked(api.deleteMatchingIssues).mockReset();
  });

  it("deletes the selected issues by default", async () => {
    vi.mocked(api.deleteIssues).mockResolvedValue(2);
    const { onDeleted } = renderDialog();

    expect(screen.getByRole("dialog").textContent).toContain("the 2 selected issues");
    fireEvent.click(screen.getByRole("button", { name: "Delete" }));

    await waitFor(() => expect(onDeleted).toHaveBeenCalledWith(2));
    expect(api.deleteIssues).toHaveBeenCalledWith([3, 4]);
    expect(api.deleteMatchingIssues).not.toHaveBeenCalled();
  });

  it("deletes every issue matching the filters once the owner opts in", async () => {
    vi.mocked(api.deleteMatchingIssues).mockResolvedValue({ deleted: 7, has_more: false });
    const { onDeleted } = renderDialog();

    fireEvent.click(screen.getByRole("checkbox", { name: "Delete every matching issue" }));
    expect(screen.getByRole("dialog").textContent).toContain("every issue in this project that matches the current filters");
    fireEvent.click(screen.getByRole("button", { name: "Delete" }));

    await waitFor(() => expect(onDeleted).toHaveBeenCalledWith(7));
    expect(api.deleteMatchingIssues).toHaveBeenCalledWith("web", { statuses: ["unresolved"] });
    expect(api.deleteIssues).not.toHaveBeenCalled();
  });

  it("keeps the dialog open with the server's error when the delete is refused", async () => {
    vi.mocked(api.deleteIssues).mockRejectedValue(new ApiError(403, "owner access required"));
    const { onDeleted } = renderDialog();

    fireEvent.click(screen.getByRole("button", { name: "Delete" }));

    expect((await screen.findByRole("alert")).textContent).toBe("owner access required");
    expect(onDeleted).not.toHaveBeenCalled();
  });
});
