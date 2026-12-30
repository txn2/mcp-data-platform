import type { WorkGroup, WorkItem } from "@/api/portal/hooks/work";
import { stateOf, STATES } from "../projects/work/workWords";

// The headings of a grouped list. The server puts the items in their order and
// counts each heading over every page, so a page only finds where one ends.

export interface ShownGroup {
  key: string;
  title: string;
  /** How many items it has on every page. */
  count: number;
  /** What is past its day. */
  late: boolean;
  items: WorkItem[];
}

export const NOBODY = "Not assigned";

/** The headings of a list grouped by due date, by the key the server gives each. */
const DUE_TITLES: Record<string, string> = { late: "Overdue", today: "Today", "7d": "Next 7 days", later: "Later", none: "No due date", closed: "Closed" };

/** Names a heading. `above` is what a project is in, by its id. */
export function titleOf({ key, label }: WorkGroup, me: string, above: Record<string, string> = {}): string {
  if (key === "") return NOBODY;
  if (key.toLowerCase() === me) return "You";
  if (label) return above[key] ? `${above[key]} › ${label}` : label;
  return DUE_TITLES[key] ?? (STATES.some((s) => s.id === key) ? stateOf(key as WorkItem["state"]).title : key);
}

/** The items of one page under their headings. `from` is how many items the pages before it have. */
export function groupItems(items: WorkItem[], groups: WorkGroup[], from: number, title: (group: WorkGroup) => string): ShownGroup[] {
  if (groups.length === 0) return items.length > 0 ? [{ key: "", title: "", count: items.length, late: false, items }] : [];
  const out: ShownGroup[] = [];
  let start = 0;
  for (const g of groups) {
    const shown = items.slice(Math.max(0, start - from), Math.max(0, start + g.count - from));
    if (shown.length > 0) out.push({ key: g.key, title: title(g), count: g.count, late: g.key === "late", items: shown });
    start += g.count;
  }
  // An item that arrived between the two counts is shown under the last heading.
  const left = items.slice(Math.max(0, start - from));
  if (left.length > 0) out[out.length - 1]?.items.push(...left);
  return out;
}
