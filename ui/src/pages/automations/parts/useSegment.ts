import type { ListState } from "@/lib/list";

/** The part of a list that is chosen above it, such as "Yours". It is a filter of the server, though none in the bar. */
export function useSegment<S extends string>(state: ListState, onState: (s: ListState) => void) {
  const { show, ...filters } = state.filters;
  const now = (show?.[0] ?? "all") as S | "all";
  const put = (next: ListState, s: S | "all") => onState({ ...next, filters: { ...next.filters, show: s === "all" ? [] : [s] } });
  return {
    now,
    shown: { ...state, filters },
    onShown: (next: ListState) => put(next, now),
    onShow: (s: S | "all") => put({ ...state, filters, page: 1 }, s),
  };
}
