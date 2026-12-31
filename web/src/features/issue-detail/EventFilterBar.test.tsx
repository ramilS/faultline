import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { ALL_TIME_WINDOW } from "@/lib/issueFilters";

import { EventFilterBar } from "./EventFilterBar";

Element.prototype.hasPointerCapture ??= () => false;
Element.prototype.setPointerCapture ??= () => {};
Element.prototype.releasePointerCapture ??= () => {};
Element.prototype.scrollIntoView ??= () => {};

function openEnvironments() {
  fireEvent.pointerDown(screen.getByRole("combobox", { name: "Environment" }), { button: 0, ctrlKey: false, pointerType: "mouse" });
}

describe("EventFilterBar", () => {
  it("returns to every environment", () => {
    const onEnvironmentChange = vi.fn();
    render(
      <EventFilterBar
        environments={["production", "staging"]}
        environment="staging"
        onEnvironmentChange={onEnvironmentChange}
        timeRange={ALL_TIME_WINDOW}
        onTimeRangeChange={() => {}}
      />
    );

    openEnvironments();
    fireEvent.click(screen.getByRole("option", { name: "All environments" }));

    expect(onEnvironmentChange).toHaveBeenCalledWith("");
  });

  it("lists the issue's environments plus an all-environments choice, and reports a change", () => {
    const onEnvironmentChange = vi.fn();

    render(
      <EventFilterBar
        environments={["production", "staging"]}
        environment=""
        onEnvironmentChange={onEnvironmentChange}
        timeRange={ALL_TIME_WINDOW}
        onTimeRangeChange={() => {}}
      />
    );

    openEnvironments();
    const options = screen.getAllByRole("option");
    expect(options.map((option) => option.textContent)).toEqual(["All environments", "production", "staging"]);

    fireEvent.click(screen.getByRole("option", { name: "staging" }));

    expect(onEnvironmentChange).toHaveBeenCalledWith("staging");
  });

  it("omits the environment select for a single-environment issue but keeps the time range control", () => {
    render(
      <EventFilterBar
        environments={["production"]}
        environment=""
        onEnvironmentChange={() => {}}
        timeRange={ALL_TIME_WINDOW}
        onTimeRangeChange={() => {}}
      />
    );

    expect(screen.queryByRole("combobox", { name: "Environment" })).toBeNull();
    screen.getByRole("button", { name: "Events: All time" });
  });

  it("omits the environment select for an issue with no environments recorded", () => {
    render(
      <EventFilterBar
        environments={[]}
        environment=""
        onEnvironmentChange={() => {}}
        timeRange={ALL_TIME_WINDOW}
        onTimeRangeChange={() => {}}
      />
    );

    expect(screen.queryByRole("combobox", { name: "Environment" })).toBeNull();
    screen.getByRole("button", { name: "Events: All time" });
  });

  it("names a chosen range as the events' range", () => {
    render(
      <EventFilterBar
        environments={[]}
        environment=""
        onEnvironmentChange={() => {}}
        timeRange={{ statsPeriod: "7d", start: "", end: "" }}
        onTimeRangeChange={() => {}}
      />
    );

    screen.getByRole("button", { name: "Events: Last 7 days" });
  });
});
