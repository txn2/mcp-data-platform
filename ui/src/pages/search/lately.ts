import { useCallback, useState } from "react";

// What the reader searched lately, kept in this browser under who they are, so
// that the next person to sign in here is not shown it. Signing out clears it.

const STORAGE_KEY = "portal-searched";
const KEPT = 5;

function read(who: string): string[] {
  try {
    const kept = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? "null") as { who?: unknown; words?: unknown } | null;
    if (!who || kept?.who !== who || !Array.isArray(kept.words)) return [];
    return kept.words.filter((w): w is string => typeof w === "string").slice(0, KEPT);
  } catch {
    return [];
  }
}

export function forgetSearches() {
  try {
    localStorage.removeItem(STORAGE_KEY);
  } catch {
    // Storage is blocked, so nothing was kept.
  }
}

/** rememberSearch puts the words first among those searched lately. */
export function rememberSearch(who: string, typed: string) {
  const words = typed.trim();
  if (!who || !words) return;
  const next = [words, ...read(who).filter((w) => w !== words)].slice(0, KEPT);
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify({ who, words: next }));
  } catch {
    // Storage is blocked: nothing is remembered.
  }
}

/** useSearched is what was searched lately, read again each time the list opens. */
export function useSearched(who: string) {
  const [words, setWords] = useState(() => read(who));
  const reread = useCallback(() => setWords(read(who)), [who]);
  const forget = useCallback(() => {
    forgetSearches();
    setWords([]);
  }, []);
  return { words, reread, forget };
}
