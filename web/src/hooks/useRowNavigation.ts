import type { MouseEvent } from "react";
import { useNavigate } from "react-router-dom";

export function useRowNavigation(to: string): (event: MouseEvent<HTMLTableRowElement>) => void {
  const navigate = useNavigate();
  return (event) => {
    if (event.defaultPrevented || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) {
      return;
    }
    if (event.target instanceof Element && event.target.closest("a, button, input, label") !== null) {
      return;
    }
    const selection = document.getSelection();
    if (selection !== null && !selection.isCollapsed) {
      return;
    }
    void navigate(to);
  };
}
