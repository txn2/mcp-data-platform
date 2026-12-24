import { finds } from "./picker";
import { pathOf, type TreeNode } from "./treeOrder";

/** One choice that stands under others. */
export interface TreeChoice extends TreeNode {
  /** What to know about it, after where it stands. */
  note?: string;
  /** Why it cannot be changed. */
  reason?: string;
  /** What went wrong with it. */
  error?: string;
}

const SHOWN = 50;
const FEW = 12;

/** The names above it, outermost first. */
export const pathText = (items: TreeChoice[], id: string) => pathOf(items, id).map((x) => x.title).join(" / ");

/** The ones that have every word in their name or in a name above them, and how many there are. */
export function foundIn(items: TreeChoice[], text: string): { shown: TreeChoice[]; total: number } {
  const all = items.filter((x) => finds({ id: x.id, name: x.title, detail: pathText(items, x.id) }, text));
  return { shown: all.slice(0, SHOWN), total: all.length };
}

/** What starts open: all of a short list, else what a chosen one stands under. */
export function openAtFirst(items: TreeChoice[], chosen: ReadonlySet<string>): Set<string> {
  if (items.length <= FEW) return new Set(items.map((x) => x.id));
  return new Set([...chosen].flatMap((id) => pathOf(items, id).map((x) => x.id)));
}
