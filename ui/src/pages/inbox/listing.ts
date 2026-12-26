import type { ServerList } from "@/api/list";
import type { ListState } from "@/lib/list";

/** What each tab that is a list is given. */
export interface TabProps {
  state: ListState;
  onState: (state: ListState) => void;
  /** The address with one conversation open beside the list. */
  hrefOf: (conversation: string) => string;
  onConversation: (id: string) => void;
}

// These lists have filters that are only on or off, and one of them at a time.

/** Which one is on, or "". */
export const chosenOf = (state: ListState): string => Object.keys(state.filters).find((f) => state.filters[f]?.includes("yes")) ?? "";

export const narrowTo = (state: ListState, filter: string): ListState => ({ ...state, page: 1, filters: filter ? { [filter]: ["yes"] } : {} });

/** How many rows a filter would show. */
export const countOf = (list: ServerList<unknown> | undefined, filter: string): number => list?.filters?.[filter]?.find((v) => v.value === "yes")?.count ?? 0;

/** The number on a choice: of all rows, or of those a filter would show. Left out until the list is here. */
export const countIn = ({ first, all }: { first?: ServerList<unknown>; all: number }, filter: string): number | undefined => {
  if (!first) return undefined;
  return filter ? countOf(first, filter) : all;
};
