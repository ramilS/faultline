import { useCallback, useEffect, useRef, useState } from "react";

import { AUTO_REFRESH_INTERVAL_MS, readAutoRefresh, writeAutoRefresh } from "@/lib/autoRefresh";
import { browserStorage } from "@/lib/theme";

export interface AutoRefreshToggle {
  readonly enabled: boolean;
  readonly setEnabled: (enabled: boolean) => void;
}

/** The viewer's remembered auto-refresh choice. */
export function useAutoRefreshPreference(): AutoRefreshToggle {
  const [enabled, setStoredEnabled] = useState(() => readAutoRefresh(browserStorage()));
  const setEnabled = useCallback((next: boolean) => {
    writeAutoRefresh(browserStorage(), next);
    setStoredEnabled(next);
  }, []);
  return { enabled, setEnabled };
}

/**
 * Calls refresh every interval while enabled and the tab is visible. A hidden
 * tab polls nothing; coming back to it refreshes at once when a tick was
 * missed, then resumes the interval.
 */
export function useAutoRefresh(enabled: boolean, refresh: () => void, intervalMs = AUTO_REFRESH_INTERVAL_MS): void {
  const latestRefresh = useRef(refresh);
  latestRefresh.current = refresh;

  useEffect(() => {
    if (!enabled) {
      return;
    }
    let lastRun = Date.now();
    let timer: ReturnType<typeof setInterval> | null = null;
    const run = () => {
      lastRun = Date.now();
      latestRefresh.current();
    };
    const start = () => {
      if (timer === null) {
        timer = setInterval(run, intervalMs);
      }
    };
    const stop = () => {
      if (timer !== null) {
        clearInterval(timer);
        timer = null;
      }
    };
    const onVisibilityChange = () => {
      if (document.visibilityState === "hidden") {
        stop();
        return;
      }
      if (Date.now() - lastRun >= intervalMs) {
        run();
      }
      start();
    };

    if (document.visibilityState !== "hidden") {
      start();
    }
    document.addEventListener("visibilitychange", onVisibilityChange);
    return () => {
      stop();
      document.removeEventListener("visibilitychange", onVisibilityChange);
    };
  }, [enabled, intervalMs]);
}
