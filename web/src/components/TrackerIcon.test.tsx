import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { TrackerIcon } from "./TrackerIcon";

function iconClass(element: React.ReactElement): string {
  return render(element).container.querySelector("svg")?.getAttribute("class") ?? "";
}

describe("TrackerIcon", () => {
  it("draws a custom tracker's icon and falls back to a ticket for an unknown name", () => {
    expect(iconClass(<TrackerIcon kind="http" icon={{ name: "flag" }} />)).toContain("lucide-flag");
    expect(iconClass(<TrackerIcon kind="http" icon={{ name: "constructor" }} />)).toContain("lucide-ticket");
    expect(iconClass(<TrackerIcon kind="" />)).toContain("lucide-ticket");
  });

  it("keeps a built-in tracker's own brand whatever the icon setting says", () => {
    expect(iconClass(<TrackerIcon kind="github" icon={{ name: "flag" }} />)).not.toContain("lucide");
  });

  it("applies a custom tracker's color only when it is #rrggbb", () => {
    const styleOf = (kind: "http" | "github", color: string) =>
      render(<TrackerIcon kind={kind} icon={{ color }} />).container.querySelector("span")?.getAttribute("style") ?? "";
    expect(styleOf("http", "#7c3aed")).toContain("#7c3aed");
    expect(styleOf("http", "red")).toBe("");
    expect(styleOf("github", "#7c3aed")).toBe("");
  });
});
