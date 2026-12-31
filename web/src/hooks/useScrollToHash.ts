import { useEffect } from "react";
import { useLocation } from "react-router-dom";

export function useScrollToHash(contentReady: boolean): void {
  const { hash } = useLocation();

  useEffect(() => {
    if (contentReady && hash !== "") {
      document.getElementById(hash.slice(1))?.scrollIntoView();
    }
  }, [contentReady, hash]);
}
