import { act, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/apiClient", () => ({
  api: {
    listIssueFeedback: vi.fn()
  }
}));

import type { UserFeedback } from "@/api";
import { api } from "@/apiClient";

import { UserFeedbackSection } from "./UserFeedbackSection";

const listIssueFeedback = vi.mocked(api.listIssueFeedback);

function buildFeedback(overrides: Partial<UserFeedback> = {}): UserFeedback {
  return {
    id: "9ec79c33-ec99-42ab-8353-589fcb2e04dc",
    event_id: "6f2c1e94-a3b0-4d4f-9b6e-2a7c0d8e5f13",
    issue_id: 42,
    received_at: "2026-11-30T10:15:02Z",
    source: "feedback",
    name: "Jane Doe",
    contact_email: "jane@example.com",
    message: "The checkout button does nothing.",
    url: "https://shop.example.com/checkout",
    environment: "staging",
    release: null,
    ...overrides
  };
}

describe("UserFeedbackSection", () => {
  beforeEach(() => {
    listIssueFeedback.mockReset();
  });

  it("lists the issue's feedback with its count, author and page, as plain text", async () => {
    listIssueFeedback.mockResolvedValue({ feedback: [buildFeedback()], total: 3 });

    render(<UserFeedbackSection issueId={42} />);

    await screen.findByText("The checkout button does nothing.");
    expect(listIssueFeedback).toHaveBeenCalledExactlyOnceWith(42);
    screen.getByText("3 submissions, newest 1 shown");
    screen.getByText(/Jane Doe <jane@example\.com>/);
    screen.getByText("https://shop.example.com/checkout");
    expect(screen.queryByRole("link")).toBeNull();
  });

  it("shows nothing when the issue has no feedback", async () => {
    listIssueFeedback.mockResolvedValue({ feedback: [], total: 0 });

    const { container } = render(<UserFeedbackSection issueId={42} />);
    await act(async () => {});

    expect(listIssueFeedback).toHaveBeenCalledWith(42);
    expect(container.childElementCount).toBe(0);
  });

  it("offers a retry when the feedback cannot be loaded", async () => {
    listIssueFeedback.mockRejectedValue(new Error("Network down"));

    render(<UserFeedbackSection issueId={42} />);

    await screen.findByText("Network down");
    screen.getByRole("button", { name: "Try again" });
  });
});
