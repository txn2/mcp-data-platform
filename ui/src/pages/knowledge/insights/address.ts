import type { InsightsOf } from "@/api/portal/hooks/insights";
import { fromAddress, toAddress, type ListState } from "@/lib/list";

// The addresses of the insight pages. An insight carries the list it was
// opened from, so that Previous, Next and the way back lead through that list.

export const INSIGHTS_PATH = "/knowledge/insights";

const OF = "of";

export interface InsightsAddress {
  of: InsightsOf;
  state: ListState;
  /** The query, to go on with. */
  search: string;
}

const isOf = (value: string | null): value is InsightsOf => value === "review" || value === "everyone";

/** What an address of these pages asks for. Only a reviewer is shown more than their own. */
export function readInsights(path: string, reviews: boolean): InsightsAddress {
  const search = /\?[^#]*/.exec(path)?.[0] ?? "";
  const asked = new URLSearchParams(search).get(OF);
  return { of: reviews && isOf(asked) ? asked : "mine", state: fromAddress(search), search };
}

const query = (of: InsightsOf, state?: ListState) => {
  const start = of === "mine" ? "" : `?${OF}=${of}`;
  return state ? toAddress(state, start) : start;
};

export const insightsPath = (of: InsightsOf, state?: ListState) => INSIGHTS_PATH + query(of, state);

export const insightPath = (id: string, of: InsightsOf = "mine", state?: ListState) => `${INSIGHTS_PATH}/${encodeURIComponent(id)}${query(of, state)}`;
