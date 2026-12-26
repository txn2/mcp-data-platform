import type { AppFlow, Wire } from "./items";

// Where each item stands: in columns from left to right, in the direction of
// the data, so that no line has to be read backwards.

export const HEIGHT = 56;
const ROW = HEIGHT + 10;
const ROUNDS = 12;
/** Widths of an item and of the room between two columns, the widest first. */
const SIZES = [[210, 80], [196, 64], [180, 54], [168, 48], [150, 40], [136, 26], [124, 22]] as const;
/** Below this width an item has room for its name only. */
export const NARROW = 180;
/** Below this width the name needs the room at its sides. */
export const TIGHT = 130;

export interface Placed {
  width: number;
  height: number;
  /** Of one item. */
  item: number;
  gap: number;
  at: Map<string, { x: number; y: number }>;
}

type Way = [from: string, to: string];

/** The ways without those that lead back in a circle, such as two automations that each read what the other writes. */
function onward(ids: string[], ways: Way[]): Way[] {
  const open = new Set<string>();
  const done = new Set<string>();
  const kept: Way[] = [];
  const visit = (id: string) => {
    open.add(id);
    for (const way of ways.filter(([from]) => from === id)) {
      if (open.has(way[1])) continue;
      kept.push(way);
      if (!done.has(way[1])) visit(way[1]);
    }
    open.delete(id);
    done.add(id);
  };
  // What nothing leads to comes first, so that a circle is cut where the work enters it.
  const entered = new Set(ways.map(([, to]) => to));
  for (const id of [...ids.filter((i) => !entered.has(i)), ...ids]) if (!done.has(id)) visit(id);
  return kept;
}

/** The column of each item: one after everything that leads to it. */
function columnsOf(ids: string[], all: Way[]): Map<string, number> {
  const ways = onward(ids, all);
  const at = new Map(ids.map((id) => [id, 0]));
  for (let moved = true; moved; ) {
    moved = false;
    for (const [from, to] of ways) {
      if (at.get(to)! > at.get(from)!) continue;
      at.set(to, at.get(from)! + 1);
      moved = true;
    }
  }
  // What nothing leads to stands right before the first item that it leads to.
  for (const id of ids) {
    if (ways.some(([, to]) => to === id)) continue;
    const next = ways.filter(([from]) => from === id).map(([, to]) => at.get(to)!);
    if (next.length) at.set(id, Math.max(0, Math.min(...next) - 1));
  }
  return at;
}

const mean = (all: number[]) => all.reduce((a, b) => a + b, 0) / all.length;

/** The rows of each column, near what an item is linked to. */
function rowsOf(columns: string[][], ways: Way[]): Map<string, number> {
  const y = new Map<string, number>();
  const tall = Math.max(...columns.map((c) => c.length));
  const settle = (column: string[]) => column.forEach((id, i) => y.set(id, i + (tall - column.length) / 2));
  columns.forEach(settle);
  const near = new Map<string, string[]>();
  for (const [a, b] of ways) {
    near.set(a, [...(near.get(a) ?? []), b]);
    near.set(b, [...(near.get(b) ?? []), a]);
  }
  for (let round = 0; round < ROUNDS; round++) {
    for (const column of columns) {
      const want = new Map(column.map((id) => [id, near.has(id) ? mean(near.get(id)!.map((n) => y.get(n)!)) : y.get(id)!]));
      column.sort((a, b) => want.get(a)! - want.get(b)!);
      settle(column);
    }
  }
  return y;
}

/** Fits the items to the width there is, as long as their names can be read. */
export function layOut({ items, wires }: Pick<AppFlow, "items" | "wires">, room: number): Placed {
  const linked = new Set(wires.flatMap((w) => [w.from, w.to]));
  const ids = items.filter((i) => linked.has(i.id)).map((i) => i.id);
  const alone = items.filter((i) => !linked.has(i.id)).map((i) => i.id);
  const ways = wires.map((w): Way => [w.from, w.to]);
  const column = columnsOf(ids, ways);
  const used = [...new Set(column.values())].sort((a, b) => a - b);
  const columns = used.map((c) => ids.filter((id) => column.get(id) === c));
  const [item, gap] = SIZES.find(([w, g]) => columns.length * (w + g) - g <= room) ?? SIZES[SIZES.length - 1]!;
  const y = columns.length ? rowsOf(columns, ways) : new Map<string, number>();
  const at = new Map<string, { x: number; y: number }>();
  columns.forEach((c, i) => c.forEach((id) => at.set(id, { x: i * (item + gap), y: y.get(id)! * ROW })));
  const tall = Math.max(0, ...columns.map((c) => c.length)) * ROW;
  // What has no link stands below, side by side.
  const across = Math.max(1, Math.floor((room + 10) / (item + 10)));
  const top = tall ? tall + 14 : 0;
  alone.forEach((id, i) => at.set(id, { x: (i % across) * (item + 10), y: top + Math.floor(i / across) * ROW }));
  const width = Math.max(columns.length * (item + gap) - gap, Math.min(alone.length, across) * (item + 10) - 10, 0);
  return { width, height: top + Math.ceil(alone.length / across) * ROW, item, gap, at };
}

/** The line of a link, which bends right before the item it leads to. */
export function pathOf({ from, to }: Pick<Wire, "from" | "to">, { at, item, gap }: Placed): string {
  const [a, b] = [at.get(from)!, at.get(to)!];
  const [sx, sy, ey] = [a.x + item, a.y + HEIGHT / 2, b.y + HEIGHT / 2];
  const end = b.x - 3;
  if (b.x <= a.x) {
    // Back to a column before: around below both.
    const low = Math.max(a.y, b.y) + HEIGHT + 5;
    return `M${sx} ${sy}h8V${low}H${b.x - 12}V${ey}H${end}`;
  }
  if (sy === ey) return `M${sx} ${sy}H${end}`;
  const mx = b.x - gap / 2;
  const bend = Math.min(14, gap / 2 - 3);
  return `M${sx} ${sy}H${mx - bend}C${mx} ${sy} ${mx} ${ey} ${mx + bend} ${ey}H${end}`;
}
