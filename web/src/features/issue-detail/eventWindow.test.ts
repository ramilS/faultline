import assert from "node:assert/strict";
import { test } from "node:test";

import { ALL_TIME_WINDOW, STATS_PERIODS } from "../../lib/issueFilters.ts";
import { paramsWithTimeRange, resolveTimeRange, sharedIssueUrl, timeRangeFromParams } from "./eventWindow.ts";

const AT = new Date("2026-09-09T12:00:00.000Z");

const PERIOD_MS: Record<(typeof STATS_PERIODS)[number], number> = {
  "24h": 24 * 60 * 60 * 1000,
  "7d": 7 * 24 * 60 * 60 * 1000,
  "14d": 14 * 24 * 60 * 60 * 1000,
  "30d": 30 * 24 * 60 * 60 * 1000,
  "90d": 90 * 24 * 60 * 60 * 1000
};

for (const period of STATS_PERIODS) {
  test(`resolves the "${period}" preset to an absolute window ending at "at"`, () => {
    const resolved = resolveTimeRange({ statsPeriod: period, start: "", end: "" }, AT);

    assert.equal(resolved.statsPeriod, "");
    assert.equal(resolved.end, AT.toISOString());
    assert.equal(Date.parse(resolved.end) - Date.parse(resolved.start), PERIOD_MS[period]);
  });
}

test("passes the all-time window through unchanged", () => {
  const resolved = resolveTimeRange({ ...ALL_TIME_WINDOW }, AT);

  assert.deepEqual(resolved, ALL_TIME_WINDOW);
});

test("passes an already-absolute custom range through unchanged", () => {
  const custom = { statsPeriod: "" as const, start: "2026-08-01T00:00:00.000Z", end: "2026-08-31T23:59:59.999Z" };

  const resolved = resolveTimeRange(custom, AT);

  assert.deepEqual(resolved, custom);
});

test("two calls at different instants for the same preset produce different absolute bounds", () => {
  const first = resolveTimeRange({ statsPeriod: "24h", start: "", end: "" }, AT);
  const later = resolveTimeRange({ statsPeriod: "24h", start: "", end: "" }, new Date(AT.getTime() + 60 * 60 * 1000));

  assert.notEqual(first.start, later.start);
  assert.notEqual(first.end, later.end);
});

test("a time range survives the trip through the address, next to other parameters", () => {
  for (const range of [
    { statsPeriod: "7d", start: "", end: "" },
    { statsPeriod: "", start: "2026-09-01T00:00:00.000Z", end: "2026-09-08T00:00:00.000Z" },
    ALL_TIME_WINDOW
  ] as const) {
    const params = paramsWithTimeRange(new URLSearchParams("event=evt-1&statsPeriod=24h"), range);

    assert.equal(params.get("event"), "evt-1");
    assert.deepEqual(timeRangeFromParams(params), range);
  }
});

test("an unknown period or half a range in the address reads as all time", () => {
  for (const search of ["statsPeriod=5y", "statsPeriod=toString", "start=2026-09-01T00:00:00.000Z"]) {
    assert.deepEqual(timeRangeFromParams(new URLSearchParams(search)), ALL_TIME_WINDOW, search);
  }
});

test("a shared link names the event on screen and freezes a relative period", () => {
  const frozen = resolveTimeRange({ statsPeriod: "24h", start: "", end: "" }, AT);
  const shared = new URL(sharedIssueUrl("https://f.example/acme/issues/42?environment=staging&statsPeriod=24h&event=old", "new", frozen));

  assert.equal(shared.pathname, "/acme/issues/42");
  assert.deepEqual(Object.fromEntries(shared.searchParams), {
    environment: "staging",
    event: "new",
    start: frozen.start,
    end: frozen.end
  });
});

test("a link shared before the events load keeps the event of the address", () => {
  assert.equal(new URL(sharedIssueUrl("https://f.example/acme/issues/42?event=linked", null, ALL_TIME_WINDOW)).search, "?event=linked");
});
