import { useState } from "react";

/**
 * What a person types or chooses, shown at once, while the address follows a
 * moment later. The address brings its own value when a link or Back changed
 * it. A value that was sent from here and comes back changes nothing: more may
 * have been typed since.
 */
export function useAhead<T>(there: T, keyOf: (value: T) => string) {
  const key = keyOf(there);
  const [at, setAt] = useState({ value: there, from: key });
  if (at.from !== key) setAt({ value: there, from: key });
  return {
    value: at.value,
    set: (value: T) => setAt((now) => ({ ...now, value })),
    /** Said together with sending it. */
    sent: (value: T) => setAt((now) => ({ ...now, from: keyOf(value) })),
  };
}

/** Words are the same with a space behind them, which is often the start of the next one. */
export const wordsKey = (words: string): string => words.trim();
