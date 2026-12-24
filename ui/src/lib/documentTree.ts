import { placesIn } from "./documentFind";
import { plural } from "./values";

// JSON as names and values that open, for a person who reads and does not
// write it.

/** What stands where a value was taken out because it may be a secret. */
const HIDDEN = new Set(["[REDACTED]", "[hidden]"]);

export type Box = Record<string, unknown> | unknown[];

export const isBox = (v: unknown): v is Box => typeof v === "object" && v !== null;
export const isHidden = (v: unknown): boolean => typeof v === "string" && HIDDEN.has(v);

/** "3 values", "2 items". */
export const sizeOf = (v: Box): string => (Array.isArray(v) ? plural(v.length, "item") : plural(Object.keys(v).length, "value"));

/** A value in words. Each kind of nothing says which it is. */
export function wordsOf(v: unknown): string {
  if (isHidden(v)) return "Hidden, because it may be a secret";
  if (v === null) return "Nothing";
  if (v === "") return "Empty text";
  if (!isBox(v)) return String(v);
  if (Object.keys(v).length > 0) return "";
  return Array.isArray(v) ? "No items" : "No values";
}

/** Whether a value is said in words of ours, not its own. */
export const isGap = (v: unknown): boolean => isHidden(v) || v === null || v === "" || isBox(v);

export interface TreeRow {
  path: string;
  name: string;
  /** One of a list, named by its place. */
  item: boolean;
  value: unknown;
  depth: number;
  /** Set where it holds others. */
  open?: boolean;
}

/** The rest of a group that is not shown yet. */
export interface TreeMore {
  path: string;
  more: number;
  depth: number;
}

export type TreeEntry = TreeRow | TreeMore;

export const isMore = (e: TreeEntry): e is TreeMore => "more" in e;

/** How many of one group are shown at a time. */
export const GROUP_PART = 50;
// A group this small is open from the start, at the top.
const SMALL = 12;

export interface TreeView {
  /** What the reader opened or closed, by path. */
  opened: Record<string, boolean>;
  /** Set by "Open all" and "Close all". */
  all?: boolean;
  /** How many of a group are shown, where it is more than the first part. */
  limits: Record<string, number>;
}

type Child = Pick<TreeRow, "path" | "name" | "item" | "value">;

// A name may hold the sign that divides a path.
const step = (name: string) => name.replace(/~/g, "~0").replace(/\//g, "~1");

const childrenOf = (box: Box, path: string): Child[] =>
  Array.isArray(box)
    ? box.map((value, i) => ({ path: `${path}/${i}`, name: String(i + 1), item: true, value }))
    : Object.entries(box).map(([name, value]) => ({ path: `${path}/${step(name)}`, name, item: false, value }));

const holdsOthers = (v: unknown): v is Box => isBox(v) && Object.keys(v).length > 0;

/** The rows as the reader opened them. */
export function treeRows(root: Box, view: TreeView, path = "", depth = 0): TreeEntry[] {
  const all = childrenOf(root, path);
  const limit = view.limits[path] ?? GROUP_PART;
  const out = all.slice(0, limit).flatMap((c): TreeEntry[] => {
    if (!holdsOthers(c.value)) return [{ ...c, depth }];
    const open = view.opened[c.path] ?? view.all ?? (depth === 0 && Object.keys(c.value).length <= SMALL);
    return [{ ...c, depth, open }, ...(open ? treeRows(c.value, view, c.path, depth + 1) : [])];
  });
  return all.length > limit ? [...out, { path, more: all.length - limit, depth }] : out;
}

export interface TreePlace {
  path: string;
  part: "name" | "value";
  from: number;
}

export interface TreeFound {
  rows: TreeRow[];
  places: TreePlace[];
}

const ownPlaces = (c: Child, words: string): TreePlace[] => [
  ...(c.item ? [] : placesIn(c.name, words).map((p) => ({ path: c.path, part: "name" as const, from: p.from }))),
  ...placesIn(wordsOf(c.value), words).map((p) => ({ path: c.path, part: "value" as const, from: p.from })),
];

/**
 * The rows that hold the words, inside the groups they are in. A group the
 * reader closed while looking still counts what is in it.
 */
export function searchTree(root: Box, words: string, closed: Record<string, boolean>, path = "", depth = 0): TreeFound {
  const out: TreeFound = { rows: [], places: [] };
  for (const c of childrenOf(root, path)) {
    const own = ownPlaces(c, words);
    const inner = holdsOthers(c.value) ? searchTree(c.value, words, closed, c.path, depth + 1) : null;
    if (!inner) {
      if (own.length > 0) out.rows.push({ ...c, depth });
      out.places.push(...own);
      continue;
    }
    if (own.length + inner.places.length === 0) continue;
    const open = inner.places.length > 0 && !closed[c.path];
    out.rows.push({ ...c, depth, open });
    if (open) out.rows = out.rows.concat(inner.rows);
    out.places = out.places.concat(own, inner.places);
  }
  return out;
}

// Of a long list of found rows, only those near the place are drawn.
const MOST_DRAWN = 140;
const BEFORE = 30;
const AFTER = 70;

/** The rows near one place, under the groups that hold them. */
export function rowsNear(rows: TreeRow[], path: string | undefined): TreeRow[] {
  if (rows.length <= MOST_DRAWN) return rows;
  const at = Math.max(0, rows.findIndex((r) => r.path === path));
  const from = Math.max(0, at - BEFORE);
  const first = rows[from]!;
  return [...rows.slice(0, from).filter((r) => first.path.startsWith(`${r.path}/`)), ...rows.slice(from, at + AFTER)];
}
