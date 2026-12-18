import type { PageArrangement } from "@/api/portal/hooks/projectPages";
import type { ProjectItem } from "@/api/portal/hooks/projects";
import { compareNames } from "@/lib/sortByName";

/**
 * arrangeLinked is the linked pages in the order the list shows them (#3145):
 * the pinned page first, then the lead's order, then any page the order does
 * not name A–Z; with no order set, A–Z.
 */
export function arrangeLinked(linked: ProjectItem[], { order, pinned }: PageArrangement): ProjectItem[] {
  const rank = new Map(order.map((id, i) => [id, i]));
  const place = (it: ProjectItem) => (it.id === pinned ? -1 : (rank.get(it.id) ?? order.length));
  return [...linked].sort((a, b) => place(a) - place(b) || compareNames(a.name, b.name));
}

/** orderOf is the list as shown, as an order: every page but the pinned one. */
export function orderOf(shown: ProjectItem[], pinned: string): string[] {
  return shown.map((it) => it.id).filter((x) => x !== pinned);
}

/** moved is the order after one page moves by step (-1 up, +1 down) in the list as shown; the pinned page stays first. */
export function moved(shown: ProjectItem[], pinned: string, id: string, step: -1 | 1): string[] {
  const ids = orderOf(shown, pinned);
  const at = ids.indexOf(id);
  const to = at + step;
  if (at < 0 || to < 0 || to >= ids.length) return ids;
  const [moving] = ids.splice(at, 1);
  ids.splice(to, 0, moving as string);
  return ids;
}

/** descriptionOf is a linked page's description, "" for none. */
export function descriptionOf(it: ProjectItem): string {
  const d = it.facts.description;
  return typeof d === "string" ? d : "";
}

/** Snippet is the words around a match in a description, the match apart so it can be marked. */
export interface Snippet {
  before: string;
  match: string;
  after: string;
}

const AROUND = 3;

/** snippet is the few words around q in text, or null when q is not in it. */
export function snippet(text: string, q: string): Snippet | null {
  const at = q ? text.toLowerCase().indexOf(q) : -1;
  if (at < 0) return null;
  const head = text.slice(0, at).split(/\s+/);
  const tail = text.slice(at + q.length).split(/\s+/);
  const before = head.slice(-AROUND - 1).join(" ");
  const after = tail.slice(0, AROUND + 1).join(" ");
  return {
    before: (head.length > AROUND + 1 ? "…" : "") + before,
    match: text.slice(at, at + q.length),
    after: after + (tail.length > AROUND + 1 ? "…" : ""),
  };
}
