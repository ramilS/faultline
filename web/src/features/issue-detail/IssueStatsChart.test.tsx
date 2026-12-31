import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter, useLocation } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";

vi.mock("@/apiClient", () => ({ api: { getIssueStats: vi.fn() } }));

import { api } from "@/apiClient";

import { IssueStatsChart } from "./IssueStatsChart";

function Search() {
  return <output aria-label="Search">{useLocation().search}</output>;
}

function renderChart(search: string) {
  render(
    <MemoryRouter initialEntries={[`/shop/issues/1${search}`]}>
      <IssueStatsChart slug="shop" issueId={1} />
      <Search />
    </MemoryRouter>
  );
}

beforeEach(() => {
  vi.mocked(api.getIssueStats).mockReset().mockResolvedValue([]);
});

it("reads the period from the address", async () => {
  renderChart("?chart=90d");

  await screen.findByText("No events in this period.");
  expect(api.getIssueStats).toHaveBeenCalledExactlyOnceWith(1, "90d");
});

it("writes a chosen period next to the other parameters", async () => {
  renderChart("?event=evt-1");
  await screen.findByText("No events in this period.");

  fireEvent.click(screen.getByRole("button", { name: "14d" }));

  await screen.findByText("No events in this period.");
  expect(screen.getByRole("status", { name: "Search" }).textContent).toBe("?event=evt-1&chart=14d");
  expect(api.getIssueStats).toHaveBeenLastCalledWith(1, "14d");
});
