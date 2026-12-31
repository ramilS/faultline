import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/apiClient", () => ({ api: { listIssueChanges: vi.fn() } }));

import type { IssueChange, IssueSummary } from "@/api";
import { api } from "@/apiClient";

import { IssueChangesSection } from "./IssueChangesSection";

const listIssueChanges = vi.mocked(api.listIssueChanges);
const issue = { id: 42 } as IssueSummary;

function rename(id: number, title: string, overrides: Partial<Pick<IssueChange, "author" | "source" | "issue_id">> = {}): IssueChange {
  return {
    id,
    issue_id: 42,
    kind: "title",
    author: { id: 3, name: "Ann", kind: "human" },
    source: "dashboard",
    api_token_id: null,
    oauth_grant_id: null,
    created_at: "2026-12-30T10:00:00Z",
    before: { title: "" },
    after: { title },
    ...overrides
  };
}

describe("IssueChangesSection", () => {
  beforeEach(() => {
    listIssueChanges.mockReset();
  });

  it("shows who changed the issue and marks an agent", async () => {
    listIssueChanges.mockResolvedValue({
      changes: [rename(2, "By bot", { author: { id: 9, name: "Nightly triage", kind: "agent" }, source: "mcp" }), rename(1, "By Ann", { issue_id: 7 })],
      next_before: null
    });

    render(<IssueChangesSection issue={issue} />);

    const [byBot, byAnn] = await screen.findAllByRole("listitem");
    within(byBot).getByText("Title: computed title → “By bot”");
    within(byBot).getByText("Nightly triage");
    within(byBot).getByText("Agent");
    within(byBot).getByText("via MCP");
    within(byAnn).getByText("Ann");
    within(byAnn).getByText("on merged issue #7");
    expect(within(byBot).queryByText(/merged issue/)).toBeNull();
    expect(within(byAnn).queryByText("Agent")).toBeNull();
    expect(screen.queryByRole("button", { name: "Show older" })).toBeNull();
  });

  it("appends older changes on request", async () => {
    listIssueChanges
      .mockResolvedValueOnce({ changes: [rename(8, "Newest")], next_before: 8 })
      .mockResolvedValueOnce({ changes: [rename(7, "Oldest")], next_before: null });
    render(<IssueChangesSection issue={issue} />);

    fireEvent.click(await screen.findByRole("button", { name: "Show older" }));

    await screen.findByText(/Oldest/);
    screen.getByText(/Newest/);
    expect(listIssueChanges).toHaveBeenLastCalledWith(42, 8);
    expect(screen.queryByRole("button", { name: "Show older" })).toBeNull();
  });

  it("reads the history again once the issue has changed", async () => {
    listIssueChanges.mockResolvedValueOnce({ changes: [], next_before: null });
    const { rerender } = render(<IssueChangesSection issue={issue} />);
    await waitFor(() => expect(listIssueChanges).toHaveBeenCalledTimes(1));
    expect(screen.queryByText("History")).toBeNull();
    listIssueChanges.mockResolvedValueOnce({ changes: [rename(1, "Renamed")], next_before: null });

    rerender(<IssueChangesSection issue={{ ...issue }} />);

    await screen.findByText(/Renamed/);
    await waitFor(() => expect(listIssueChanges).toHaveBeenCalledTimes(2));
  });

  it("offers a retry when the history cannot be loaded", async () => {
    listIssueChanges.mockRejectedValue(new Error("Network down"));

    render(<IssueChangesSection issue={issue} />);

    await screen.findByText("Network down");
    screen.getByRole("button", { name: "Try again" });
  });
});
