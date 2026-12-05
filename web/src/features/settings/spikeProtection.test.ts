import assert from "node:assert/strict";
import { test } from "node:test";

import type { SpikeProtection } from "../../api.ts";
import { describeLimit, parseSpikeProtection, spikeProtectionFormValues } from "./spikeProtection.ts";

const protection: SpikeProtection = {
  enabled: null,
  multiplier: 20,
  floor_per_hour: null,
  defaults: { enabled: true, multiplier: 10, floor_per_hour: 1000 },
  effective: { enabled: true, multiplier: 20, floor_per_hour: 1000 },
  baseline_per_hour: 87,
  limit_per_hour: 1740,
  events_last_hour: 12,
  spikes: []
};

test("the form starts from the project's own values, empty for a default", () => {
  assert.deepEqual(spikeProtectionFormValues(protection), {
    mode: "default",
    multiplier: "20",
    floorPerHour: ""
  });
  assert.equal(spikeProtectionFormValues({ ...protection, enabled: false }).mode, "off");
});

test("empty fields and the default mode follow the instance default", () => {
  assert.deepEqual(
    parseSpikeProtection({
      mode: "default",
      multiplier: " ",
      floorPerHour: ""
    }),
    {
      ok: true,
      input: { enabled: null, multiplier: null, floor_per_hour: null }
    }
  );
  assert.deepEqual(
    parseSpikeProtection({
      mode: "on",
      multiplier: "5",
      floorPerHour: " 300 "
    }),
    {
      ok: true,
      input: { enabled: true, multiplier: 5, floor_per_hour: 300 }
    }
  );
});

test("refuses what the server would refuse", () => {
  const cases: ReadonlyArray<[string, string, string]> = [
    ["1", "", "multiplier"],
    ["1001", "", "multiplier"],
    ["2.5", "", "multiplier"],
    ["", "0", "minimum"],
    ["", "10000001", "minimum"],
    ["", "ten", "minimum"]
  ];
  for (const [multiplier, floorPerHour, field] of cases) {
    const parsed = parseSpikeProtection({
      mode: "on",
      multiplier,
      floorPerHour
    });
    assert.equal(parsed.ok, false, `${multiplier}/${floorPerHour}`);
    assert.match(parsed.ok ? "" : parsed.error, new RegExp(field));
  }
});

test("describeLimit says where the limit comes from", () => {
  assert.equal(describeLimit(protection), "1,740 events an hour (20 × 87 events an hour)");
  assert.equal(
    describeLimit({
      ...protection,
      baseline_per_hour: 3,
      limit_per_hour: 1000
    }),
    "1,000 events an hour, the minimum: 20 × 3 events an hour is below it"
  );
  assert.equal(
    describeLimit({
      ...protection,
      baseline_per_hour: null,
      limit_per_hour: 1000
    }),
    "1,000 events an hour, the minimum: less than a day of history"
  );
});
