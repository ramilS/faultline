import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/apiClient", () => ({
  api: { getSpikeProtection: vi.fn(), updateSpikeProtection: vi.fn() }
}));

import type { SpikeProtection } from "@/api";
import { api } from "@/apiClient";

import { SpikeProtectionForm } from "./SpikeProtectionForm";

const getSpikeProtection = vi.mocked(api.getSpikeProtection);
const updateSpikeProtection = vi.mocked(api.updateSpikeProtection);

const protection: SpikeProtection = {
  enabled: null,
  multiplier: null,
  floor_per_hour: null,
  defaults: { enabled: true, multiplier: 10, floor_per_hour: 1000 },
  effective: { enabled: true, multiplier: 10, floor_per_hour: 1000 },
  baseline_per_hour: 250,
  limit_per_hour: 2500,
  events_last_hour: 2600,
  spikes: [
    {
      started_at: "2026-12-05T10:00:00Z",
      last_dropped_at: "2026-12-05T10:20:00Z",
      ended_at: null,
      active: true,
      dropped: 1234,
      limit_per_hour: 2500,
      baseline_per_hour: 250
    }
  ]
};

function save() {
  fireEvent.click(screen.getByRole("button", { name: "Save spike protection" }));
}

describe("SpikeProtectionForm", () => {
  beforeEach(() => {
    getSpikeProtection.mockReset();
    updateSpikeProtection.mockReset();
    getSpikeProtection.mockResolvedValue(protection);
  });

  it("shows the limit, an ongoing spike and its dropped events", async () => {
    render(<SpikeProtectionForm slug="shop" />);

    expect(await screen.findByText("2,500 events an hour (10 × 250 events an hour)")).toBeDefined();
    expect(screen.getByText("Dropping events")).toBeDefined();
    expect(screen.getByText("1,234 dropped above 2,500 events an hour")).toBeDefined();
    expect((screen.getByLabelText("Multiple of usual rate") as HTMLInputElement).placeholder).toBe("Default: 10");
  });

  it("saves the project's own values and shows the server's answer", async () => {
    updateSpikeProtection.mockResolvedValue({ ...protection, multiplier: 20, limit_per_hour: 5000 });
    render(<SpikeProtectionForm slug="shop" />);

    fireEvent.change(await screen.findByLabelText("Multiple of usual rate"), { target: { value: "20" } });
    save();

    await waitFor(() =>
      expect(updateSpikeProtection).toHaveBeenCalledWith("shop", { enabled: null, multiplier: 20, floor_per_hour: null })
    );
    expect(await screen.findByText("Saved.")).toBeDefined();
    expect(screen.getByText(/^5,000 events an hour/)).toBeDefined();
  });

  it("refuses an out-of-range minimum without calling the server", async () => {
    render(<SpikeProtectionForm slug="shop" />);

    fireEvent.change(await screen.findByLabelText("Minimum, events an hour"), { target: { value: "0" } });
    save();

    expect((await screen.findByRole("alert")).textContent).toContain("between 1 and 10,000,000");
    expect(updateSpikeProtection).not.toHaveBeenCalled();
  });
});
