import { useEffect } from "react";

import { useLatest } from "./useLatest";

/**
 * A window listens for Escape too, on the document. While `on`, this hears it
 * first, so one press closes the list or empties the box, and not the window.
 */
export function useEscapeFirst(on: boolean, run: () => void) {
  const latest = useLatest(run);
  useEffect(() => {
    if (!on) return;
    const hear = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.isComposing) return;
      e.preventDefault();
      e.stopPropagation();
      latest.current();
    };
    window.addEventListener("keydown", hear, true);
    return () => window.removeEventListener("keydown", hear, true);
  }, [on, latest]);
}
