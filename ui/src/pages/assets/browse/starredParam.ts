import { useCallback, useEffect, useState } from "react";

// The Assets page's Starred filter lives in the address as ?starred=1 (#3073),
// so a reload or a shared link keeps it; turning it off removes the parameter.

const PARAM = "starred";

/** Whether a query string turns the Starred filter on. */
export function readStarred(search: string): boolean {
  return new URLSearchParams(search).get(PARAM) === "1";
}

/** search with the Starred filter set or removed, every other parameter kept. */
export function withStarred(search: string, on: boolean): string {
  const sp = new URLSearchParams(search);
  if (on) sp.set(PARAM, "1");
  else sp.delete(PARAM);
  const out = sp.toString();
  return out ? `?${out}` : "";
}

/** The Starred filter, read from and written to the address. */
export function useStarredParam(): [boolean, (on: boolean) => void] {
  const [value, setValue] = useState(() => readStarred(typeof window === "undefined" ? "" : window.location.search));
  useEffect(() => {
    const onPop = () => setValue(readStarred(window.location.search));
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);
  const set = useCallback((on: boolean) => {
    const url = window.location.pathname + withStarred(window.location.search, on) + window.location.hash;
    window.history.replaceState(window.history.state, "", url);
    setValue(on);
  }, []);
  return [value, set];
}
