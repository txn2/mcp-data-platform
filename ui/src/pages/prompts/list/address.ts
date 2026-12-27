import type { Navigate } from "../parts/words";

// The parts of the address of Prompts that are the page's own.

/** "collection" is one collection with all its prompts, opened from the tab Collections. */
export type Tab = "mine" | "library" | "collections" | "collection";

const TABS: Tab[] = ["library", "collections", "collection"];

/** The parts of Prompts, as its tabs name them. */
export const PROMPT_TABS: { id: Exclude<Tab, "collection">; label: string }[] = [
  { id: "mine", label: "My prompts" },
  { id: "library", label: "Library" },
  { id: "collections", label: "Collections" },
];

export const promptTabPath = (tab: string, route = "/prompts") => (tab === "mine" ? route : `${route}?tab=${tab}`);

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
    onTab: (tab: string) => onNavigate(promptTabPath(tab, route)),
  };
}
