import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/lib/clipboard", () => ({ copyToClipboard: vi.fn() }));

import { copyToClipboard } from "@/lib/clipboard";

import { SetupWithAiDialog } from "./SetupWithAiDialog";

const DSN = "http://abc123@localhost:3000/4";

describe("SetupWithAiDialog", () => {
  beforeEach(() => {
    vi.mocked(copyToClipboard).mockReset();
  });

  it("opens a prompt for the project's platform and copies it as shown", () => {
    render(<SetupWithAiDialog slug="shop" projectPlatform="python-django" dsn={DSN} />);

    fireEvent.click(screen.getByRole("button", { name: "Set up with AI" }));

    const prompt = screen.getByLabelText("Setup prompt").textContent ?? "";
    expect(prompt).toContain("Stack: Python.");
    expect(prompt).toContain(`- DSN: ${DSN}`);
    fireEvent.click(screen.getByRole("button", { name: "Copy prompt" }));
    expect(copyToClipboard).toHaveBeenCalledWith(prompt, "Setup prompt");
  });

  it("tells a member the assistant will ask for the DSN", () => {
    render(<SetupWithAiDialog slug="shop" projectPlatform="go" dsn={null} />);

    fireEvent.click(screen.getByRole("button", { name: "Set up with AI" }));

    expect(screen.getByLabelText("Setup prompt").textContent).toContain("- DSN: ask me for it");
    expect(screen.getByText(/only an owner can see this project/)).toBeDefined();
  });
});
