import { useCallback, useState } from "react";

function read(key: string, atFirst: boolean): boolean {
  try {
    const kept = localStorage.getItem(key);
    return kept === null ? atFirst : kept === "true";
  } catch {
    return atFirst;
  }
}

/** A yes or no of the frame that stays in this browser. */
export function useRemembered(key: string, atFirst: boolean): [boolean, (next: boolean) => void] {
  const [value, setValue] = useState(() => read(key, atFirst));
  const set = useCallback((next: boolean) => {
    setValue(next);
    try {
      localStorage.setItem(key, String(next));
    } catch {
      // Storage is blocked: it lasts as long as the page.
    }
  }, [key]);
  return [value, set];
}
