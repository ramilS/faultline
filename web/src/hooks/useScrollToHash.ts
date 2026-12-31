import { useEffect } from "react";
import { useLocation } from "react-router-dom";

const SETTLE_MS = 5000;
const READER_INPUT = ["wheel", "touchstart", "pointerdown", "keydown"] as const;

export function useScrollToHash(contentReady: boolean): void {
  const { hash } = useLocation();

  useEffect(() => {
    if (!contentReady || hash === "") {
      return;
    }
    const scroll = () => document.getElementById(hash.slice(1))?.scrollIntoView();
    scroll();
    const observer = new ResizeObserver(scroll);
    observer.observe(document.body);
    const stop = () => observer.disconnect();
    const timer = setTimeout(stop, SETTLE_MS);
    READER_INPUT.forEach((event) => window.addEventListener(event, stop, { once: true }));
    return () => {
      stop();
      clearTimeout(timer);
      READER_INPUT.forEach((event) => window.removeEventListener(event, stop));
    };
  }, [contentReady, hash]);
}
