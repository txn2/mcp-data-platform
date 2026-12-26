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
  // By key, so that a key that changes with the page reads its own value at once.
  const [chosen, setChosen] = useState<Record<string, boolean>>({});
  const value = chosen[key] ?? read(key, atFirst);
  const set = useCallback((next: boolean) => {
    setChosen((was) => ({ ...was, [key]: next }));
    try {
      localStorage.setItem(key, String(next));
    } catch {
      // Storage is blocked: it lasts as long as the page.
    }
  }, [key]);
  return [value, set];
}
