import { render } from "@testing-library/react";
import { siGithub } from "simple-icons";
import { describe, expect, it } from "vitest";

import { BrandIcon } from "./BrandIcon";

describe("BrandIcon", () => {
  it("draws a known brand in the text colour, hidden from assistive technology", () => {
    const { container } = render(<BrandIcon category="tracker" value="github" />);

    const svg = container.querySelector("svg");
    expect(svg?.getAttribute("fill")).toBe("currentColor");
    expect(svg?.getAttribute("aria-hidden")).toBe("true");
    expect(svg?.querySelector("path")?.getAttribute("d")).toBe(siGithub.path);
  });

  it.each([
    ["os", "Windows 11", "lucide-monitor"],
    ["tracker", "http", "lucide-ticket"],
    ["channel", "slack", "lucide-message-square"],
    ["channel", "webhook", "lucide-webhook"]
  ] as const)("falls back to a generic icon for %s %s", (category, value, iconClass) => {
    const { container } = render(<BrandIcon category={category} value={value} />);

    const svg = container.querySelector("svg");
    expect(svg?.classList.contains(iconClass)).toBe(true);
    expect(svg?.getAttribute("aria-hidden")).toBe("true");
  });
});
