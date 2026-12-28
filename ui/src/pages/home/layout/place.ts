import type { Width } from "../widgets/contract";

/** Where the widgets of Home stand. One pure function that the page, dragging and the keyboard all use. */

export const GAP = 12;
export const COLUMNS = 6;
export const WIDTHS: Width[] = [2, 3, 4, 6];

export interface Placeable {
  id: string;
  column: number;
  width: Width;
}

export interface Spot {
  x: number;
  y: number;
  w: number;
  h: number;
  column: number;
}

export interface Places {
  at: Record<string, Spot>;
  /** How high all of it is. */
  height: number;
  /** How many columns there are at this width, and how wide each is. */
  columns: number;
  unit: number;
}

/** Six columns on a wide page, two on a narrow one, one on a phone. */
export const columnsAt = (width: number): number => (width >= 1000 ? COLUMNS : width >= 640 ? 2 : 1);

/** How many columns a widget takes, and which one it begins in, at a number of columns. */
function span({ column, width }: Placeable, columns: number, tops: number[]): [from: number, wide: number] {
  if (columns === COLUMNS) return [Math.min(column, COLUMNS - width), width];
  if (columns === 1) return [0, 1];
  // Of two columns, a wide widget takes both, and a narrow one goes where there is room first.
  return width > 3 ? [0, 2] : [tops[1]! < tops[0]! ? 1 : 0, 1];
}

/**
 * Each widget goes to its column, as high as the widgets before it allow. So
 * none overlaps another, whatever its height, and there is nothing to repair
 * when a list gets longer.
 */
export function place(items: Placeable[], width: number, heightOf: (id: string) => number): Places {
  const columns = columnsAt(width);
  const unit = Math.max(0, (width - GAP * (columns - 1)) / columns);
  const tops = Array<number>(columns).fill(0);
  const at: Record<string, Spot> = {};
  for (const item of items) {
    const [from, wide] = span(item, columns, tops);
    const y = Math.max(...tops.slice(from, from + wide));
    const h = heightOf(item.id);
    at[item.id] = { x: from * (unit + GAP), y, w: wide * unit + (wide - 1) * GAP, h, column: from };
    tops.fill(y + h + GAP, from, from + wide);
  }
  return { at, height: Math.max(0, Math.max(...tops) - GAP), columns, unit };
}

const movedTo = <T,>(items: T[], from: number, to: number): T[] => {
  const next = [...items];
  next.splice(to, 0, ...next.splice(from, 1));
  return next;
};

/** The arrangement with a widget where it was dragged to: its left top corner at x and y. */
export function dragged<T extends Placeable>(items: T[], id: string, { x, y }: { x: number; y: number }, width: number, heightOf: (id: string) => number): T[] {
  const now = items.findIndex((it) => it.id === id);
  const { columns, unit } = place([], width, heightOf);
  const it = items[now]!;
  const column = columns === COLUMNS ? Math.max(0, Math.min(COLUMNS - it.width, Math.round(x / (unit + GAP)))) : it.column;
  const list = column === it.column ? items : items.map((o) => (o === it ? { ...it, column } : o));
  let best = { far: Infinity, order: list };
  for (let to = 0; to < list.length; to++) {
    const order = movedTo(list, now, to);
    // Of two places equally near, the one that changes the order less.
    const far = Math.abs(place(order, width, heightOf).at[id]!.y - y) + Math.abs(to - now) * 0.01;
    if (far < best.far) best = { far, order };
  }
  return best.order;
}

/** One column to the side, or the same arrangement at the edge and where there are not six. */
function sideways<T extends Placeable>(items: T[], it: T, by: number, width: number): T[] {
  const column = it.column + by;
  if (columnsAt(width) !== COLUMNS || column < 0 || column + it.width > COLUMNS) return items;
  return items.map((o) => (o === it ? { ...it, column } : o));
}

/** The arrangement after an arrow key on a widget's grip, or the same one where there is no further place. */
export function nudged<T extends Placeable>(items: T[], id: string, key: string, width: number, heightOf: (id: string) => number): T[] {
  const now = items.findIndex((it) => it.id === id);
  const it = items[now]!;
  const by = key === "ArrowLeft" || key === "ArrowUp" ? -1 : 1;
  if (key === "ArrowLeft" || key === "ArrowRight") return sideways(items, it, by, width);
  const top = (order: T[]) => place(order, width, heightOf).at[id]!.y;
  const from = top(items);
  for (let to = now + by; to >= 0 && to < items.length; to += by) {
    const order = movedTo(items, now, to);
    if ((top(order) - from) * by > 0) return order;
  }
  return items;
}

/** The width nearest to where the right edge of a widget was dragged to. */
export function widthAt(edge: number, width: number): Width {
  const { columns, unit } = place([], width, () => 0);
  const want = (edge + GAP) / (unit + GAP);
  if (columns !== COLUMNS) return want > 1.5 ? 4 : 2;
  return WIDTHS.reduce((a, b) => (Math.abs(b - want) < Math.abs(a - want) ? b : a));
}

/** The column where a new widget comes to stand highest at the end of Home. */
export function columnAtEnd(items: Placeable[], wide: Width, width: number, heightOf: (id: string) => number): number {
  const { at } = place(items, Math.max(width, 1000), heightOf);
  const bottoms = Array.from({ length: COLUMNS }, (_, c) => Math.max(0, ...items.filter((it) => at[it.id]!.column <= c && c < at[it.id]!.column + it.width).map((it) => at[it.id]!.y + at[it.id]!.h)));
  let best = { y: Infinity, column: 0 };
  for (let column = 0; column + wide <= COLUMNS; column++) {
    const y = Math.max(...bottoms.slice(column, column + wide));
    if (y < best.y) best = { y, column };
  }
  return best.column;
}
