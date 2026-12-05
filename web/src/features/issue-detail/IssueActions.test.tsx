import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// IssueActions reads the signed-in user via useSession() to mark them in the
// assignee menu — mocking it here is the smallest way to render the component
// without standing up a real SessionProvider (which probes `/auth/me`). The
// share button under test here doesn't touch the session at all.
const sessionRole = vi.hoisted(() => ({ current: "member" }));
vi.mock("@/features/auth/SessionProvider", () => ({
  useSession: () => ({
    session: { state: "authenticated", user: { id: 1, name: "Ada", email: "ada@example.com", role: sessionRole.current } }
  })
}));

// The share button reads `window.location.href` at click time rather than
// render time — this is the behaviour under test, so the URL is pinned here
// rather than left to whatever jsdom's default is.
const SHARE_URL = "https://app.example.com/acme/issues/42?event=evt-9";

// CopyButton calls this to perform the actual clipboard write. Mocking it is
// the only way to observe what was copied, following the same pattern
// CopyButton.test.tsx uses.
vi.mock("@/lib/clipboard", () => ({
  copyToClipboard: vi.fn(),
  copyLoadedText: vi.fn()
}));

vi.mock("@/apiClient", () => ({
  api: { patchIssue: vi.fn(), getIssueDigest: vi.fn(), getIssueFixPrompt: vi.fn(), deleteIssues: vi.fn() }
}));

import { api } from "@/apiClient";
import { copyLoadedText, copyToClipboard } from "@/lib/clipboard";

import type { IssueDetail, IssueStatus, IssueSummary } from "@/api";

import { IssueActions } from "./IssueActions";

const mockedCopyToClipboard = vi.mocked(copyToClipboard);
const patchIssue = vi.mocked(api.patchIssue);

function buildIssue(overrides: Partial<IssueSummary> = {}): IssueSummary {
  return {
    id: 42,
    project_slug: "web",
    fingerprint: "fp-1",
    title: "TimeoutError: upstream timed out",
    culprit: "billing.charge_customer",
    display_title: "",
    display_culprit: "",
    custom_title: "",
    level: "error",
    status: "unresolved",
    assignee: null,
    times_seen: 12,
    users_seen: 3,
    first_seen: "2026-09-01T00:00:00Z",
    last_seen: "2026-09-09T00:00:00Z",
    ignore_until: null,
    ...overrides
  };
}

describe("IssueActions share button", () => {
  const originalLocation = window.location;

  beforeEach(() => {
    mockedCopyToClipboard.mockReset();
    Object.defineProperty(window, "location", {
      configurable: true,
      value: { ...originalLocation, href: SHARE_URL }
    });
  });

  afterEach(() => {
    Object.defineProperty(window, "location", { configurable: true, value: originalLocation });
  });

  it("is present with a discernible name", () => {
    render(<IssueActions issue={buildIssue()} slug="acme" selectedEventId={null} onChanged={() => {}} onMerged={() => {}} onDeleted={() => {}} />);

    expect(screen.getByRole("button", { name: "Share" })).toBeDefined();
  });

  it("copies the current page URL at click time, not a value captured at render", () => {
    render(<IssueActions issue={buildIssue()} slug="acme" selectedEventId={null} onChanged={() => {}} onMerged={() => {}} onDeleted={() => {}} />);

    // Change the URL after render, before the click — a render-time read
    // would still copy the stale value the location had when this mounted.
    const laterUrl = "https://app.example.com/acme/issues/42?event=evt-10";
    Object.defineProperty(window, "location", {
      configurable: true,
      value: { ...originalLocation, href: laterUrl }
    });

    fireEvent.click(screen.getByRole("button", { name: "Share" }));

    expect(mockedCopyToClipboard).toHaveBeenCalledWith(laterUrl, "Issue link");
  });
});

describe("IssueActions digest for AI", () => {
  it("copies the digest of the event on screen", async () => {
    vi.mocked(api.getIssueDigest).mockResolvedValue("# Issue 42");
    render(<IssueActions issue={buildIssue()} slug="acme" selectedEventId="evt-9" onChanged={() => {}} onMerged={() => {}} onDeleted={() => {}} />);

    fireEvent.click(screen.getByRole("button", { name: "For AI" }));

    const [load, label] = vi.mocked(copyLoadedText).mock.calls[0];
    expect(label).toBe("Issue digest for AI");
    await expect(load()).resolves.toBe("# Issue 42");
    expect(api.getIssueDigest).toHaveBeenCalledWith(buildIssue().id, "evt-9");
  });
});

describe("IssueActions fix with AI", () => {
  it("copies the project's fix prompt for the event on screen", async () => {
    vi.mocked(copyLoadedText).mockClear();
    vi.mocked(api.getIssueFixPrompt).mockResolvedValue("Fix TypeError");
    render(<IssueActions issue={buildIssue()} slug="acme" selectedEventId="evt-9" onChanged={() => {}} onMerged={() => {}} onDeleted={() => {}} />);

    fireEvent.click(screen.getByRole("button", { name: "Fix with AI" }));

    const [load, label] = vi.mocked(copyLoadedText).mock.calls[0];
    expect(label).toBe("Fix with AI prompt");
    await expect(load()).resolves.toBe("Fix TypeError");
    expect(api.getIssueFixPrompt).toHaveBeenCalledWith(buildIssue().id, "evt-9");
  });
});

describe("IssueActions ignore menu", () => {
  beforeEach(() => {
    patchIssue.mockReset();
  });

  function pickIgnoreChoice(name: string) {
    fireEvent.pointerDown(screen.getByRole("button", { name: "Ignore" }), { button: 0, ctrlKey: false, pointerType: "mouse" });
    fireEvent.click(screen.getByRole("menuitem", { name }));
  }

  it("ignores until a condition and shows the server's result", async () => {
    const ignored: IssueDetail = {
      issue: buildIssue({ status: "ignored", ignore_until: { kind: "events", until: null, count: 100, so_far: 0 } }),
      environments: [],
      releases: [],
      tags: [],
      regression: null
    };
    patchIssue.mockResolvedValue(ignored);
    const onChanged = vi.fn();
    render(<IssueActions issue={buildIssue()} slug="acme" selectedEventId={null} onChanged={onChanged} onMerged={() => {}} onDeleted={() => {}} />);

    pickIgnoreChoice("Until 100 more events");

    expect(patchIssue).toHaveBeenCalledWith(42, { status: "ignored", ignore_until: { events: 100 } });
    await waitFor(() => expect(onChanged).toHaveBeenCalledWith(ignored));
  });

  it("ignores forever without a condition", () => {
    patchIssue.mockReturnValue(new Promise(() => {}));
    render(<IssueActions issue={buildIssue()} slug="acme" selectedEventId={null} onChanged={() => {}} onMerged={() => {}} onDeleted={() => {}} />);

    pickIgnoreChoice("Forever");

    expect(patchIssue).toHaveBeenCalledWith(42, { status: "ignored" });
  });

  it("stays available on an ignored issue so its condition can be replaced", () => {
    render(
      <IssueActions
        issue={buildIssue({ status: "ignored", ignore_until: { kind: "users", until: null, count: 10, so_far: 3 } })}
        slug="acme"
        selectedEventId={null}
        onChanged={() => {}}
        onMerged={() => {}}
        onDeleted={() => {}}
      />
    );

    expect(screen.getByRole("button", { name: "Ignore" })).toHaveProperty("disabled", false);
  });
});

describe("IssueActions status buttons", () => {
  it.each<{ status: IssueStatus; shown: string[] }>([
    { status: "unresolved", shown: ["Resolve", "Ignore"] },
    { status: "resolved", shown: ["Ignore", "Reopen"] },
    { status: "ignored", shown: ["Resolve", "Ignore", "Reopen"] }
  ])("offers $shown on a $status issue", ({ status, shown }) => {
    render(<IssueActions issue={buildIssue({ status })} slug="acme" selectedEventId={null} onChanged={() => {}} onMerged={() => {}} onDeleted={() => {}} />);

    const offered = screen
      .getAllByRole("button")
      .filter((button) => ["Resolve", "Ignore", "Reopen"].includes(button.textContent ?? ""));
    expect(offered.map((button) => button.textContent)).toEqual(shown);
    expect(offered.every((button) => !(button as HTMLButtonElement).disabled)).toBe(true);
  });
});

describe("IssueActions delete", () => {
  afterEach(() => {
    sessionRole.current = "member";
  });

  it("is not offered to a member", () => {
    render(<IssueActions issue={buildIssue()} slug="acme" selectedEventId={null} onChanged={() => {}} onMerged={() => {}} onDeleted={() => {}} />);

    expect(screen.queryByRole("button", { name: "Delete" })).toBeNull();
  });

  it("deletes the issue after an owner confirms", async () => {
    sessionRole.current = "owner";
    vi.mocked(api.deleteIssues).mockResolvedValue(1);
    const onDeleted = vi.fn();
    render(<IssueActions issue={buildIssue()} slug="acme" selectedEventId={null} onChanged={() => {}} onMerged={() => {}} onDeleted={onDeleted} />);

    fireEvent.click(screen.getByRole("button", { name: "Delete" }));
    expect(screen.getByRole("dialog", { name: "Delete this issue?" }).textContent).toContain(
      "This permanently deletes the issue and all of its events."
    );
    expect(api.deleteIssues).not.toHaveBeenCalled();
    fireEvent.click(screen.getAllByRole("button", { name: "Delete" }).at(-1)!);

    await waitFor(() => expect(onDeleted).toHaveBeenCalledOnce());
    expect(api.deleteIssues).toHaveBeenCalledWith([42]);
  });
});

describe("IssueActions rename", () => {
  beforeEach(() => {
    patchIssue.mockReset();
  });

  function detailOf(issue: IssueSummary): IssueDetail {
    return { issue, environments: [], releases: [], tags: [], regression: null };
  }

  function renderActions(issue: IssueSummary, onChanged = vi.fn()) {
    render(<IssueActions issue={issue} slug="acme" selectedEventId={null} onChanged={onChanged} onMerged={() => {}} onDeleted={() => {}} />);
    fireEvent.click(screen.getByRole("button", { name: "Rename" }));
    return onChanged;
  }

  it("saves the trimmed title and shows the server's result", async () => {
    const renamed = buildIssue({ custom_title: "Checkout fails", display_title: "Checkout fails" });
    patchIssue.mockResolvedValue(detailOf(renamed));
    const onChanged = renderActions(buildIssue());

    fireEvent.change(screen.getByLabelText("Title"), { target: { value: "  Checkout fails  " } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    expect(patchIssue).toHaveBeenCalledWith(42, { title: "Checkout fails" });
    await waitFor(() => expect(onChanged).toHaveBeenCalledWith(detailOf(renamed)));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("does not save a blank title", () => {
    renderActions(buildIssue());

    fireEvent.change(screen.getByLabelText("Title"), { target: { value: "   " } });

    expect((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("offers a reset only for a renamed issue, which clears the custom title", async () => {
    patchIssue.mockResolvedValue(detailOf(buildIssue()));
    renderActions(buildIssue({ custom_title: "Checkout fails", display_title: "Checkout fails" }));

    expect(screen.getByText(/Original title:/)).toBeDefined();
    fireEvent.click(screen.getByRole("button", { name: "Reset to original" }));

    expect(patchIssue).toHaveBeenCalledWith(42, { title: "" });
  });

  it("keeps the dialog open when the server refuses the title", async () => {
    patchIssue.mockRejectedValue(new Error("invalid title"));
    renderActions(buildIssue());

    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(patchIssue).toHaveBeenCalled());
    expect(screen.getByRole("dialog")).toBeDefined();
    expect(screen.queryByRole("button", { name: "Reset to original" })).toBeNull();
  });
});
