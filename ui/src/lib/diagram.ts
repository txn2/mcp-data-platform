import type { LucideIcon } from "lucide-react";

import { toneOf } from "./status";

/** One thing in a diagram. */
export interface DiagramNode {
  id: string;
  name: string;
  /** What it is, as people say it: "Automation". */
  kind: string;
  icon: LucideIcon;
  /** From left to right, the column it stands in. */
  column: number;
  /** A few words about it: "4,120 rows". */
  note?: string;
  /** What it stands together with. A group of more than eight starts closed. */
  group?: string;
  /** How it stands, with a word of lib/status, and why. */
  status?: { word: string; why?: string };
  /** How it differs from the version beside it. */
  change?: { mark: ChangeMark; note?: string };
  /** How many more it is linked to that the reader may not open. */
  hidden?: number;
}

export type ChangeMark = "new" | "changed" | "gone";
export const CHANGE_WORDS: Record<ChangeMark, string> = { new: "New", changed: "Changed", gone: "Removed" };

export interface DiagramEdge {
  from: string;
  to: string;
  /** Why they are linked: "reads". */
  why?: string;
  /** The one starts the other, so nothing moves along the line. */
  starts?: boolean;
  /** How much goes along it. */
  weight?: number;
}

export interface DiagramFacts {
  nodes: readonly DiagramNode[];
  edges: readonly DiagramEdge[];
}

/** What stands in one place of the drawing: a node, or a closed group of them. */
export interface DiagramBox {
  id: string;
  column: number;
  x: number;
  y: number;
  node?: DiagramNode;
  group?: { key: string; name: string; count: number; failed: number };
  /** The open group that begins with this box. */
  heading?: { key: string; name: string; closes: boolean };
}

export interface BoxEdge {
  from: string;
  to: string;
  starts: boolean;
  weight: number;
}

export interface DiagramLayout {
  columns: DiagramBox[][];
  boxes: Map<string, DiagramBox>;
  /** The box a node is drawn in: its own, or its closed group's. */
  boxOf: Map<string, string>;
  edges: BoxEdge[];
  width: number;
  height: number;
}

export const BOX = { width: 188, height: 46 };
export const GROUP_LIMIT = 8;
const COLUMN = 244;
const ROW = 56;
const HEAD = 34;
const GROUP_HEAD = 26;

export const failed = (n: DiagramNode) => n.status !== undefined && toneOf(n.status.word) === "bad";
export const groupKey = (n: DiagramNode) => (n.group === undefined ? undefined : `${n.column}|${n.group}`);

/** The groups that can be closed, by key. */
export function foldable(nodes: readonly DiagramNode[]): string[] {
  const sizes = new Map<string, number>();
  for (const n of nodes) {
    const key = groupKey(n);
    if (key) sizes.set(key, (sizes.get(key) ?? 0) + 1);
  }
  return [...sizes].filter(([, size]) => size > GROUP_LIMIT).map(([key]) => key);
}

interface Draft extends DiagramBox {
  /** What it stays together with when the column is put in order. */
  with: string;
  order: number;
}

function draft(nodes: readonly DiagramNode[], closed: ReadonlySet<string>) {
  const boxes = new Map<string, Draft>();
  const boxOf = new Map<string, string>();
  for (const n of nodes) {
    const key = groupKey(n);
    const shut = key !== undefined && closed.has(key);
    const id = shut ? `group:${key}` : n.id;
    boxOf.set(n.id, id);
    const box = boxes.get(id);
    if (box?.group) {
      box.group.count++;
      if (failed(n)) box.group.failed++;
      continue;
    }
    boxes.set(id, {
      id, x: 0, y: 0, column: n.column, with: key ?? id, order: 0,
      ...(shut ? { group: { key, name: n.group!, count: 1, failed: failed(n) ? 1 : 0 } } : { node: n }),
    });
  }
  return { boxes, boxOf };
}

/** One line for all links between two boxes. */
function join(edges: readonly DiagramEdge[], boxOf: ReadonlyMap<string, string>): BoxEdge[] {
  const joined = new Map<string, BoxEdge>();
  for (const e of edges) {
    const from = boxOf.get(e.from);
    const to = boxOf.get(e.to);
    if (!from || !to || from === to) continue;
    const key = JSON.stringify([from, to]);
    const line = joined.get(key) ?? { from, to, starts: Boolean(e.starts), weight: 0 };
    line.weight += e.weight ?? 0;
    // One link along which something moves makes the whole line solid.
    line.starts &&= Boolean(e.starts);
    joined.set(key, line);
  }
  return [...joined.values()];
}

const mean = (l: number[]) => l.reduce((a, b) => a + b, 0) / l.length;

/** Puts a column in the order of what it is linked to, so that fewer lines cross,
 * and keeps groups together. */
function tidy(column: Draft[]): Draft[] {
  const together = new Map<string, Draft[]>();
  for (const b of column) together.set(b.with, [...(together.get(b.with) ?? []), b]);
  return [...together.values()]
    .map((boxes) => ({ at: mean(boxes.map((b) => b.order)), boxes: boxes.sort((a, b) => a.order - b.order) }))
    .sort((a, b) => a.at - b.at)
    .flatMap((g) => g.boxes);
}

function order(columns: Draft[][], boxes: ReadonlyMap<string, Draft>, edges: readonly BoxEdge[]): Draft[][] {
  const near = new Map<string, Draft[]>();
  const link = (a: string, b: string) => near.set(a, [...(near.get(a) ?? []), boxes.get(b)!]);
  for (const e of edges) {
    link(e.from, e.to);
    link(e.to, e.from);
  }
  const number = (column: Draft[]) => column.forEach((b, i) => { b.order = i; });
  columns.forEach(number);
  let out = columns;
  for (let round = 0; round < 4; round++) {
    out = out.map((column) => {
      const next = column.map((b) => (near.has(b.id) ? mean(near.get(b.id)!.map((n) => n.order)) : b.order));
      column.forEach((b, i) => { b.order = next[i]!; });
      const tidied = tidy(column);
      number(tidied);
      return tidied;
    });
  }
  return out;
}

/** Stacks a column and says where it ends. An open group has its name above it. */
function stack(column: Draft[], x: number, folds: ReadonlySet<string>): number {
  let y = HEAD;
  let above: string | undefined;
  const alone = new Set(column.filter((b, _, all) => all.filter((o) => o.with === b.with).length === 1).map((b) => b.id));
  column.forEach((b, i) => {
    const group = b.node?.group !== undefined && !alone.has(b.id) ? b.with : undefined;
    if (group && group !== above) {
      b.heading = { key: group, name: b.node!.group!, closes: folds.has(group) };
      y += GROUP_HEAD;
    } else if (i > 0 && above && group !== above) y += 8;
    above = group;
    b.x = x;
    b.y = y;
    y += ROW;
  });
  return y;
}

/** Where everything stands: columns from left to right, always the same for the
 * same facts. Groups that are not opened stand as one box. */
export function layOut({ nodes, edges }: DiagramFacts, opened: ReadonlySet<string>): DiagramLayout {
  const folds = new Set(foldable(nodes));
  const { boxes, boxOf } = draft(nodes, new Set([...folds].filter((k) => !opened.has(k))));
  const lines = join(edges, boxOf);
  const all = [...boxes.values()];
  const numbers = [...new Set(all.map((b) => b.column))].sort((a, b) => a - b);
  const columns = order(numbers.map((c) => all.filter((b) => b.column === c)), boxes, lines);
  const ends = columns.map((column, i) => stack(column, 16 + i * COLUMN, folds));
  const last = new Set((columns[columns.length - 1] ?? []).map((b) => b.id));
  // A line within the last column bows out to its right.
  const bow = lines.some((e) => last.has(e.from) && last.has(e.to)) ? 84 : 32;
  return { columns, boxes, boxOf, edges: lines, width: columns.length * COLUMN - (COLUMN - BOX.width) + bow, height: Math.max(150, ...ends) + 8 };
}

/** The line from one box to another. */
export function edgePath(a: DiagramBox, b: DiagramBox, wide: boolean): string {
  const x1 = a.x + BOX.width;
  const y1 = a.y + BOX.height / 2;
  const y2 = b.y + BOX.height / 2;
  if (b.x <= a.x) {
    const right = b.x + BOX.width;
    return `M${x1} ${y1} C${x1 + 60} ${y1} ${right + 60} ${y2} ${right} ${y2}`;
  }
  const bend = (b.x - x1) / 2;
  // An arrow has its own length; a wide line runs into the box.
  return `M${x1} ${y1} C${x1 + bend} ${y1} ${b.x - bend} ${y2} ${b.x - (wide ? 2 : 6)} ${y2}`;
}

interface Link {
  from: string;
  to: string;
}

function follow(edges: readonly Link[], id: string, start: "from" | "to", end: "from" | "to"): Set<string> {
  const next = new Map<string, string[]>();
  for (const e of edges) next.set(e[start], [...(next.get(e[start]) ?? []), e[end]]);
  const seen = new Set<string>();
  const queue = [id];
  while (queue.length > 0) {
    for (const n of next.get(queue.pop()!) ?? []) {
      if (n === id || seen.has(n)) continue;
      seen.add(n);
      queue.push(n);
    }
  }
  return seen;
}

/** Everything before and after one, through any number of steps. */
export const reach = (edges: readonly Link[], id: string) => ({
  before: follow(edges, id, "to", "from"),
  after: follow(edges, id, "from", "to"),
});

/** Whether a line lies on the way to or from the chosen box. */
export const onTheWay = (e: Link, id: string, { before, after }: ReturnType<typeof reach>) =>
  e.from === id || e.to === id || (before.has(e.from) && before.has(e.to)) || (after.has(e.from) && after.has(e.to));

const byHeight = (from: DiagramBox) => (a: DiagramBox, b: DiagramBox) => Math.abs(a.y - from.y) - Math.abs(b.y - from.y);

/** The box an arrow key goes to: along a link when there is one, or to the
 * nearest in the next column. */
export function neighbor(layout: DiagramLayout, id: string, key: string): DiagramBox | undefined {
  const { columns, boxes, edges } = layout;
  const here = boxes.get(id);
  const c = columns.findIndex((column) => column.some((b) => b.id === id));
  if (!here || c < 0) return undefined;
  const row = columns[c]!.indexOf(here);
  const along = (start: "from" | "to", end: "from" | "to", by: number) => {
    const linked = edges.filter((e) => e[start] === id).map((e) => boxes.get(e[end])!);
    const beside = linked.length > 0 ? linked : [...(columns[c + by] ?? [])];
    return beside.sort(byHeight(here))[0];
  };
  const moves: Record<string, () => DiagramBox | undefined> = {
    ArrowDown: () => columns[c]![row + 1],
    ArrowUp: () => columns[c]![row - 1],
    ArrowRight: () => along("from", "to", 1),
    ArrowLeft: () => along("to", "from", -1),
    Home: () => columns[0]?.[0],
    End: () => columns[columns.length - 1]?.slice(-1)[0],
  };
  return moves[key]?.();
}

const words = (query: string) => query.toLowerCase().split(/\s+/).filter(Boolean);

/** The nodes whose name, kind, status or change holds every word. */
export function findNodes(nodes: readonly DiagramNode[], query: string): DiagramNode[] {
  const all = words(query);
  if (all.length === 0) return [];
  return nodes.filter((n) => {
    const text = [n.name, n.kind, n.status?.word, n.change && CHANGE_WORDS[n.change.mark]].filter(Boolean).join(" ").toLowerCase();
    return all.every((w) => text.includes(w));
  });
}

/** A name in pieces, those that were searched for marked. */
export function pieces(name: string, query: string): { text: string; found: boolean }[] {
  const all = words(query);
  if (all.length === 0) return [{ text: name, found: false }];
  const escaped = all.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"));
  return name
    .split(new RegExp(`(${escaped.join("|")})`, "gi"))
    .map((text, i) => ({ text, found: i % 2 === 1 }))
    .filter((p) => p.text);
}
