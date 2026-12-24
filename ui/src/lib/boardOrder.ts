// Things in an order that people change (#3287): cards in columns, items in
// sections, pages under pages. The order in the list is the order on the page.

export interface Placed {
  id: string;
  /** What it stands in: a column, a section, the page above it. */
  in: string;
}

export interface Place {
  in: string;
  /** The one it stands before. Left out, it is the last. */
  before?: string;
}

export const inside = <T extends Placed>(items: T[], where: string): T[] => items.filter((x) => x.in === where);

/** The list with one of them put somewhere else. */
export function put<T extends Placed>(items: T[], id: string, to: Place): T[] {
  const item = items.find((x) => x.id === id);
  if (!item) return items;
  const rest = items.filter((x) => x !== item);
  const before = to.before === undefined ? -1 : rest.findIndex((x) => x.id === to.before && x.in === to.in);
  const last = rest.map((x) => x.in).lastIndexOf(to.in);
  const end = last < 0 ? rest.length : last + 1;
  const at = before < 0 ? end : before;
  return [...rest.slice(0, at), { ...item, in: to.in }, ...rest.slice(at)];
}

/** Where it stands now, as a place it could be put back to. */
export function placeOf(items: Placed[], id: string): Place {
  const where = items.find((x) => x.id === id)?.in ?? "";
  const beside = inside(items, where);
  return { in: where, before: beside[beside.findIndex((x) => x.id === id) + 1]?.id };
}

export function isThere(items: Placed[], id: string, to: Place): boolean {
  const now = placeOf(items, id);
  return now.in === to.in && (now.before === to.before || to.before === id);
}

/** "2 of 5" */
export function countAt(items: Placed[], id: string): string {
  const beside = inside(items, placeOf(items, id).in);
  return `${beside.findIndex((x) => x.id === id) + 1} of ${beside.length}`;
}

export type Step = "top" | "up" | "down" | "end";

/** Where one step in its own column leads. A step that leads nowhere is left out. */
export function stepsOf(items: Placed[], id: string): Partial<Record<Step, Place>> {
  const where = placeOf(items, id).in;
  const beside = inside(items, where);
  const i = beside.findIndex((x) => x.id === id);
  return {
    ...(i > 0 && { top: { in: where, before: beside[0]!.id }, up: { in: where, before: beside[i - 1]!.id } }),
    ...(i < beside.length - 1 && { down: { in: where, before: beside[i + 2]?.id }, end: { in: where } }),
  };
}

/** Where an arrow key takes it: up and down in its column, left and right to the next one. */
export function keyPlace(items: Placed[], columns: string[], id: string, key: string): Place | undefined {
  if (key === "ArrowUp") return stepsOf(items, id).up;
  if (key === "ArrowDown") return stepsOf(items, id).down;
  const where = placeOf(items, id).in;
  const next = columns[columns.indexOf(where) + (key === "ArrowLeft" ? -1 : 1)];
  if (next === undefined || !/^Arrow(Left|Right)$/.test(key)) return undefined;
  const row = inside(items, where).findIndex((x) => x.id === id);
  return { in: next, before: inside(items, next)[row]?.id };
}
