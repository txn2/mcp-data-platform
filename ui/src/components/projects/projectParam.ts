import { useCallback, useEffect, useState } from "react";

// The project a list is filtered to lives in the address (#2990), so a
// filtered list can be bookmarked and shared and Back returns to it: project=
// names the project ("none" for In no project) and sub=0 leaves out its
// sub-projects, which are included by default.

export interface ProjectParam {
  project: string;
  sub: boolean;
}

/** readProjectParam reads the filter from a query string. */
export function readProjectParam(search: string): ProjectParam {
  const q = new URLSearchParams(search);
  return { project: q.get("project") ?? "", sub: q.get("sub") !== "0" };
}

/** withProjectParam is a query string carrying the filter, every other parameter kept. */
export function withProjectParam(search: string, p: ProjectParam): string {
  const q = new URLSearchParams(search);
  if (p.project) q.set("project", p.project);
  else q.delete("project");
  if (p.project && !p.sub) q.set("sub", "0");
  else q.delete("sub");
  const s = q.toString();
  return s ? `?${s}` : "";
}

/** useProjectParam is the filter in the address, a setter that rewrites the address in place, and a reader for a page that stays mounted while the portal moves to another address. */
export function useProjectParam(): [ProjectParam, (p: ProjectParam) => void, () => void] {
  const [value, setValue] = useState<ProjectParam>(() => readProjectParam(typeof window === "undefined" ? "" : window.location.search));
  const reread = useCallback(() => setValue(readProjectParam(window.location.search)), []);
  useEffect(() => {
    window.addEventListener("popstate", reread);
    return () => window.removeEventListener("popstate", reread);
  }, [reread]);
  const set = useCallback((p: ProjectParam) => {
    const url = window.location.pathname + withProjectParam(window.location.search, p) + window.location.hash;
    window.history.replaceState(window.history.state, "", url);
    setValue(p);
  }, []);
  return [value, set, reread];
}
