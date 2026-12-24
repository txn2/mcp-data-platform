// Things that stand under other things (#3287). Each names the one above it in
// `in`, and "" is the top.
import { inside, placeOf, stepsOf, type Place, type Placed } from "./boardOrder";
import { finds } from "./picker";

export interface TreeNode extends Placed {
  title: string;
  description?: string;
}

/** The ones above it, the outermost first. */
export function pathOf<T extends Placed>(nodes: T[], id: string): T[] {
  const path: T[] = [];
  let up = nodes.find((x) => x.id === id)?.in;
  while (up) {
    const node = nodes.find((x) => x.id === up);
    if (!node || path.includes(node)) break;
    path.unshift(node);
    up = node.in;
  }
  return path;
}

/** All that stands under it, at every level. */
export const under = <T extends Placed>(nodes: T[], id: string): T[] =>
  inside(nodes, id).flatMap((x) => [x, ...under(nodes, x.id)]);

/** Nothing can stand under itself. */
export const canStandIn = (nodes: Placed[], id: string, where: string): boolean =>
  where !== id && !under(nodes, id).some((x) => x.id === where);

export const hits = (node: TreeNode, text: string): boolean =>
  finds({ id: node.id, name: node.title, detail: node.description }, text);

export interface TreeRow<T> {
  node: T;
  /** From 0. */
  depth: number;
  has: boolean;
  open: boolean;
}

/** What is on screen: the open ones, or while something is looked for, what fits and what it stands under. */
export function rowsOf<T extends TreeNode>(nodes: T[], open: ReadonlySet<string>, text = ""): TreeRow<T>[] {
  const beneath = new Map<string, T[]>();
  for (const x of nodes) beneath.set(x.in, [...(beneath.get(x.in) ?? []), x]);
  const fits = text.trim() ? new Set(nodes.filter((x) => hits(x, text)).flatMap((x) => [x.id, ...pathOf(nodes, x.id).map((p) => p.id)])) : null;
  const rows: TreeRow<T>[] = [];
  const walk = (where: string, depth: number) => {
    for (const node of beneath.get(where) ?? []) {
      if (fits && !fits.has(node.id)) continue;
      const has = beneath.has(node.id);
      const isOpen = has && (fits !== null || open.has(node.id));
      rows.push({ node, depth, has, open: isOpen });
      if (isOpen) walk(node.id, depth + 1);
    }
  };
  walk("", 0);
  return rows;
}

/** Where Alt with an arrow takes it: up, down, under the one above it, or out beside the one it stands under. */
export function altPlace(nodes: Placed[], id: string, key: string): Place | undefined {
  const { up, down } = stepsOf(nodes, id);
  if (key === "ArrowUp") return up;
  if (key === "ArrowDown") return down;
  if (key === "ArrowRight") return up?.before ? { in: up.before } : undefined;
  const above = nodes.find((x) => x.id === id)?.in;
  return key === "ArrowLeft" && above ? placeOf(nodes, above) : undefined;
}
