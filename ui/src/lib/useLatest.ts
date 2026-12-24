import { useLayoutEffect, useRef, type RefObject } from "react";

/** The newest value of something, for code that runs later: a new function from
 * the parent must not build an editor's extensions, or a list, anew. */
export function useLatest<T>(value: T): RefObject<T> {
  const latest = useRef(value);
  useLayoutEffect(() => {
    latest.current = value;
  });
  return latest;
}
