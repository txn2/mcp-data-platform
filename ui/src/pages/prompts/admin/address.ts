import type { PromptShow } from "@/api/prompts/types";
import type { Navigate } from "../parts/words";

// The parts of the address that are this page's own: which prompts, and the
// request that is open.

export type Show = Extract<PromptShow, "all" | "requests" | "owner-left">;
const SHOWS: Show[] = ["requests", "owner-left"];

export function useAdminAddress(currentPath: string, onNavigate: Navigate) {
  const [route = "", search = ""] = currentPath.split("#")[0]!.split("?");
  const q = new URLSearchParams(search);
  const open = (id: string | null, opts?: { replace: boolean }) => {
    const next = new URLSearchParams(search);
    if (id) next.set("open", id);
    else next.delete("open");
    onNavigate(next.size > 0 ? `${route}?${next}` : route, opts);
  };
  return {
    show: SHOWS.find((s) => s === q.get("show")) ?? "all",
    terms: q.getAll("attr"),
    /** The request that is open. */
    opened: q.get("open"),
    onOpened: open,
    /** Another part of the list starts without the filters of this one. */
    onShow: (show: Show) => onNavigate(show === "all" ? route : `${route}?show=${show}`),
    onTerms: (terms: string[]) => {
      const next = new URLSearchParams(search);
      next.delete("attr");
      next.delete("page");
      terms.forEach((t) => next.append("attr", t));
      onNavigate(next.size > 0 ? `${route}?${next}` : route, { replace: true });
    },
  };
}
