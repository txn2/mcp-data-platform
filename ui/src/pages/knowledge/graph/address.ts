export const GRAPH_PATH = "/knowledge/graph";

/** What the page shows, all of it in the address. */
export interface GraphView {
  /** One item with what is around it, everything, or how two items hang together. */
  show: "around" | "all" | "way";
  /** The item in the middle, or the beginning of the way. */
  around: string;
  to: string;
  steps: number;
  tag: string;
  only: "" | "alone" | "deleted";
  /** Kinds that are switched off. */
  off: string[];
  /** The item whose details are open. */
  item: string;
}

const EMPTY: GraphView = { show: "around", around: "", to: "", steps: 1, tag: "", only: "", off: [], item: "" };

const oneOf = <T extends string>(value: string | null, known: readonly T[], instead: T): T => known.find((k) => k === value) ?? instead;

const stepsOf = (text: string) => (/^[123]$/.test(text) ? Number(text) : EMPTY.steps);

export function readView(path: string): GraphView {
  const q = new URLSearchParams(/\?([^#]*)/.exec(path)?.[1] ?? "");
  const said = (key: keyof GraphView) => q.get(key) ?? "";
  return {
    show: oneOf(q.get("show"), ["around", "all", "way"], "around"),
    around: said("around"),
    to: said("to"),
    steps: stepsOf(said("steps")),
    tag: said("tag"),
    only: oneOf(q.get("only"), ["", "alone", "deleted"], ""),
    off: said("off").split(",").filter(Boolean),
    item: said("item"),
  };
}

/** The address of a view. What is as usual is left out. */
export function viewPath(view: Partial<GraphView>): string {
  const all = { ...EMPTY, ...view };
  const q = new URLSearchParams();
  for (const key of Object.keys(EMPTY) as (keyof GraphView)[]) {
    const value = String(all[key]);
    if (value && value !== String(EMPTY[key])) q.set(key, value);
  }
  const text = q.toString();
  return text ? `${GRAPH_PATH}?${text}` : GRAPH_PATH;
}

/** The graph, with one page or table in the middle. */
export const graphPath = (reference?: string) => viewPath({ around: reference ?? "" });
