import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { siFirefox } from "simple-icons";
import { expect, it } from "vitest";

import type { IssueDetail, TagFacet } from "@/api";

import { TagFacets } from "./TagFacets";

function facet(key: string, value = "x"): TagFacet {
  const seen = "2026-11-20T00:00:00Z";
  return { key, values: [{ value, times_seen: 1, first_seen: seen, last_seen: seen }] };
}

it("lists the project's own tags before the context fields", () => {
  const detail = {
    environments: [],
    releases: [],
    tags: [facet("app.version"), facet("device"), facet("tenant")]
  } as unknown as IssueDetail;
  render(
    <MemoryRouter>
      <TagFacets slug="mobile" detail={detail} />
    </MemoryRouter>
  );

  const headings = screen.getAllByRole("heading", { level: 3 }).map((heading) => heading.textContent);
  expect(headings).toEqual(["tenant", "app.version", "device"]);
});

it("puts a brand icon beside context values only", () => {
  const detail = {
    environments: [],
    releases: [],
    tags: [facet("browser.name", "Firefox"), facet("tenant", "Safari")]
  } as unknown as IssueDetail;
  render(
    <MemoryRouter>
      <TagFacets slug="mobile" detail={detail} />
    </MemoryRouter>
  );

  const firefoxPaths = [...screen.getByText("Firefox").querySelectorAll("path")].map((path) => path.getAttribute("d"));
  expect(firefoxPaths).toContain(siFirefox.path);
  expect(screen.getByText("Safari").querySelectorAll("svg")).toHaveLength(1);
});
