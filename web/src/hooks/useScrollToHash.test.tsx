import { fireEvent, render } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { useScrollToHash } from "./useScrollToHash";

let resize: () => void = () => undefined;
const scrolled = vi.fn();

class DrivenObserver {
  constructor(private readonly callback: () => void) {}
  observe(): void {
    resize = this.callback;
  }
  disconnect(): void {
    resize = () => undefined;
  }
}

beforeEach(() => {
  scrolled.mockReset();
  vi.useFakeTimers();
  vi.stubGlobal("ResizeObserver", DrivenObserver);
  Element.prototype.scrollIntoView = scrolled;
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

function Page() {
  useScrollToHash(true);
  return <section id="telegram" />;
}

function openAtTelegram() {
  render(
    <MemoryRouter initialEntries={["/settings/account#telegram"]}>
      <Page />
    </MemoryRouter>
  );
}

it("returns to the section when content above it grows", () => {
  openAtTelegram();
  resize();

  expect(scrolled).toHaveBeenCalledTimes(2);
});

it.each([
  ["the reader scrolls", () => fireEvent.wheel(window)],
  ["the page has had time to load", () => vi.advanceTimersByTime(5000)]
])("leaves the page alone once %s", (_when, happen) => {
  openAtTelegram();
  happen();
  resize();

  expect(scrolled).toHaveBeenCalledTimes(1);
});
