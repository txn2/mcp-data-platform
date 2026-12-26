export const GRAPH_PATH = "/knowledge/graph";

export type ViewName = "network" | "type" | "table";

/** What the page shows, all of it in the address. */
export interface GraphView {
  view: ViewName;
  /** The selected item. */
  item: string;
  /** An item that belongs to the selected topic, or SMALL. */
  topic: string;
  /** The item whose links alone are shown, and how many steps from it. */
  around: string;
  steps: number;
  /** A connection is looked for between these two. */
  connect: boolean;
  from: string;
  to: string;
  check: "" | "unlinked" | "deleted";
  /** Types that are hidden. */
  off: string[];
}

const EMPTY: GraphView = { view: "network", item: "", topic: "", around: "", steps: 1, connect: false, from: "", to: "", check: "", off: [] };

/** Nothing selected, in the view that is open. */
export const NOTHING: Partial<GraphView> = { item: "", topic: "", around: "", steps: 1, connect: false, from: "", to: "", check: "" };

const oneOf = <T extends string>(value: string | null, known: readonly T[], instead: T): T => known.find((k) => k === value) ?? instead;

export function readView(path: string): GraphView {
  const q = new URLSearchParams(/\?([^#]*)/.exec(path)?.[1] ?? "");
  const text = (key: keyof GraphView) => q.get(key) ?? "";
  return {
    view: oneOf(q.get("view"), ["network", "type", "table"], "network"),
    item: text("item"),
    topic: text("topic"),
    around: text("around"),
    steps: Number(oneOf(q.get("steps"), ["1", "2", "3"], "1")),
    connect: q.has("connect"),
    from: text("from"),
    to: text("to"),
    check: oneOf(q.get("check"), ["", "unlinked", "deleted"], ""),
    off: text("off").split(",").filter(Boolean),
  };
}

/** The address of a view. What is as usual is left out. */
export function viewPath(view: Partial<GraphView>): string {
  const all = { ...EMPTY, ...view };
  const q = new URLSearchParams();
  for (const key of Object.keys(EMPTY) as (keyof GraphView)[]) {
    const value = String(all[key]);
    if (value !== String(EMPTY[key])) q.set(key, value);
  }
  const text = q.toString();
  return text ? `${GRAPH_PATH}?${text}` : GRAPH_PATH;
}

/** The graph, with the links of one page or table. */
export const graphPath = (reference = "") => viewPath({ item: reference, around: reference });
