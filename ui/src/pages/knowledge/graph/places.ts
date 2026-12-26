import { compareNames } from "@/lib/sortByName";
import { kindOrder, markOf } from "./kinds";
import type { Layout } from "./layout";
import { reach, type Network, type Topic } from "./network";

// Where each item is in each view.

export interface Places {
  x: Float32Array;
  y: Float32Array;
  /** 1 for an item that is shown. */
  on: Uint8Array;
  /** By type: the types of the columns, the rows, and the width of a column. */
  grid?: Grid;
}

export interface Grid {
  columns: string[];
  rows: { topic: number; middle: number; height: number }[];
  gap: number;
}

const TURN = 2.39996;
const CIRCLE = Math.PI * 2;

const empty = (count: number): Places => ({ x: new Float32Array(count), y: new Float32Array(count), on: new Uint8Array(count) });

export function networkPlaces(net: Network, layout: Layout, off: ReadonlySet<string>): Places {
  return { x: layout.x, y: layout.y, on: Uint8Array.from(net.items, (i) => Number(!off.has(i.kind))) };
}

/** Types that are close to each other share a column. */
const COLUMNS: [name: string, kinds: string[]][] = [
  ["resource", ["resource"]],
  ["dataset", ["dataset", "column", "connection", "schema_document"]],
  ["script", ["script"]],
  ["asset", ["asset", "collection"]],
  ["knowledge_page", ["knowledge_page"]],
  ["glossary_term", ["glossary_term", "glossary_node", "tag", "domain", "data_product"]],
  ["prompt", ["prompt"]],
];

const columnOf = (kind: string) => Math.max(0, COLUMNS.findIndex(([, kinds]) => kinds.includes(kind)));

/** Rows are lower where there are fewer items. */
const heightOf = (most: number) => Math.max(34, 8.2 * Math.sqrt(most) + 22);

/** The least width of a column. */
const GAP = 190;
const MOST_STRETCH = 2.2;

/** One column for each type and one row for each topic, in the shape of the screen. */
export function typePlaces(net: Network, topics: Topic[], off: ReadonlySet<string>, size: { width: number; height: number }): Places {
  const out = empty(net.items.length);
  const column = net.items.map((i) => (off.has(i.kind) ? -1 : columnOf(i.kind)));
  const shown = topics.map((t) => ({ topic: t.id, items: t.items.filter((i) => column[i]! >= 0) })).filter((r) => r.items.length > 0);
  const used = COLUMNS.map((_, c) => c).filter((c) => shown.some((r) => r.items.some((i) => column[i] === c)));
  const cells = shown.map(({ items }) => used.map((c) => items.filter((i) => column[i] === c)));
  const heights = cells.map((row) => heightOf(Math.max(...row.map((c) => c.length))));
  const high = heights.reduce((sum, h) => sum + h, 0);
  const wide = Math.max(1, used.length - 0.4);
  const shape = Math.max(100, size.width - GAP) / Math.max(200, size.height - 90);
  const gap = Math.max(GAP, (high * shape) / wide);
  // A narrow screen has room to spare between the rows.
  const stretch = Math.max(1, Math.min(MOST_STRETCH, (gap * wide) / shape / Math.max(1, high)));
  let top = 0;
  const rows = shown.map(({ topic }, r) => {
    const height = heights[r]! * stretch;
    const middle = top + height / 2;
    top += height;
    cells[r]!.forEach((cell, c) => cell.forEach((i, n) => {
      const from = 7.2 * Math.sqrt(n + 0.3);
      out.on[i] = 1;
      out.x[i] = c * gap + Math.cos(n * TURN) * from * 1.7 * Math.min(1.7, gap / GAP);
      out.y[i] = middle + Math.sin(n * TURN) * from * 0.5;
    }));
    return { topic, middle, height };
  });
  return { ...out, grid: { columns: used.map((c) => COLUMNS[c]![0]), rows, gap } };
}

/** One item in the center and the rest in rings around it, by the number of steps. */
export function aroundPlaces(net: Network, center: number, steps: number, off: ReadonlySet<string>): Places {
  const out = empty(net.items.length);
  const { list, far, by } = reach(net, center, steps, off);
  const angle = new Map([[center, 0]]);
  out.on[center] = 1;
  const parent = (i: number) => angle.get(net.pairs[by.get(i)!]!.find((o) => o !== i)!)!;
  const kindThenName = (a: number, b: number) => {
    const [p, q] = [net.items[a]!, net.items[b]!];
    return markOf(p.kind).family - markOf(q.kind).family || kindOrder(p.kind) - kindOrder(q.kind) || compareNames(p.name, q.name);
  };
  let radius = 0;
  for (let step = 1; step <= steps; step++) {
    const ring = list.filter((i) => far.get(i) === step).sort((a, b) => (step === 1 ? 0 : parent(a) - parent(b)) || kindThenName(a, b));
    radius = Math.max(radius + (step === 1 ? 170 : 125), (ring.length * (step === 1 ? 20 : 11)) / CIRCLE);
    ring.forEach((i, n) => {
      const a = (n / ring.length) * CIRCLE - CIRCLE / 4;
      angle.set(i, a);
      out.x[i] = Math.cos(a) * radius * 1.25;
      out.y[i] = Math.sin(a) * radius * 0.85;
      out.on[i] = 1;
    });
  }
  return out;
}
