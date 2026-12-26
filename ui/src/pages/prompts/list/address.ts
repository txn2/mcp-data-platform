import type { Navigate } from "../parts/words";

// The parts of the address of Prompts that are the page's own.

/** "collection" is one collection with all its prompts, opened from the tab Collections. */
export type Tab = "mine" | "library" | "collections" | "collection";

const TABS: Tab[] = ["library", "collections", "collection"];

export function useOwnAddress(currentPath: string, onNavigate: Navigate) {
  const [route = "", search = ""] = currentPath.split("#")[0]!.split("?");
  const q = new URLSearchParams(search);
  const write = (change: (next: URLSearchParams) => void) => {
    const next = new URLSearchParams(search);
    change(next);
    next.delete("page");
    onNavigate(next.size > 0 ? `${route}?${next}` : route, { replace: true });
  };
  return {
    tab: TABS.find((t) => t === q.get("tab")) ?? "mine",
    terms: q.getAll("attr"),
    /** The prompts of a collection stand together, unless one list was asked for. */
    grouped: q.get("group") !== "none",
    onTerms: (terms: string[]) => write((next) => { next.delete("attr"); terms.forEach((t) => next.append("attr", t)); }),
    onGrouped: (on: boolean) => write((next) => (on ? next.delete("group") : next.set("group", "none"))),
    /** Another tab starts without the search and the filters of this one. */
    onTab: (tab: string) => onNavigate(tab === "mine" ? route : `${route}?tab=${tab}`),
  };
}
