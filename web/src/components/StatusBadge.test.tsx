import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { StatusBadge } from "./StatusBadge";

describe("StatusBadge", () => {
  it("names the version a resolved issue is fixed in", () => {
    render(<StatusBadge status="resolved" resolvedIn="0.5.2" />);
    expect(screen.getByText("Resolved in 0.5.2")).toBeDefined();
  });

  it("shows a plain label when no version was named", () => {
    render(<StatusBadge status="resolved" resolvedIn={null} />);
    expect(screen.getByText("Resolved")).toBeDefined();
  });
});
