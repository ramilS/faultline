import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { CspViolationPanel } from "./CspViolationPanel";
import type { CspViolation } from "./payloadReaders";

const violation: CspViolation = {
  effectiveDirective: "script-src-elem",
  blockedUri: "https://evil.example.net/x.js",
  documentUri: "https://shop.example.com/checkout",
  sourceFile: "https://shop.example.com/app.js",
  lineNumber: 12,
  columnNumber: 7,
  disposition: "enforce",
  violatedDirective: "script-src-elem",
  sample: "",
  originalPolicy: "script-src 'self'"
};

describe("CspViolationPanel", () => {
  it("shows the directive, the blocked and document URIs and the source line", () => {
    render(<CspViolationPanel violation={violation} />);

    expect(screen.getByText("Effective directive").nextSibling?.textContent).toBe("script-src-elem");
    expect(screen.getByText("Blocked URI").nextSibling?.textContent).toBe("https://evil.example.net/x.js");
    expect(screen.getByText("Document URI").nextSibling?.textContent).toBe("https://shop.example.com/checkout");
    expect(screen.getByText("Source").nextSibling?.textContent).toBe("https://shop.example.com/app.js:12:7");
    expect(screen.queryByText("Sample")).toBeNull();
    expect(screen.queryByRole("link")).toBeNull();
  });

  it("shows the source file alone when the report gives no position", () => {
    render(<CspViolationPanel violation={{ ...violation, lineNumber: null, columnNumber: null }} />);

    expect(screen.getByText("Source").nextSibling?.textContent).toBe("https://shop.example.com/app.js");
  });
});
