import type { WebAnswer, WebEdge, WebNode } from "@/api/portal/hooks/knowledgeWeb";
import { compareNames, compareOrdinal } from "@/lib/sortByName";
import { kindOrder, markOf, wordsOf } from "./kinds";
import type { Layout } from "./layout";
import { LOOSE, type Pair } from "./topics";

// The network as the page works with it: items and links by their numbers.

export interface Item extends WebNode {
  /** How many links it has. */
  links: number;
}

export interface Network {
  items: Item[];
  links: WebEdge[];
  /** The two items of each link. */
  pairs: Pair[];
  /** The links of each item. */
  beside: number[][];
  /** All items, those with the most links first. */
  byLinks: number[];
  at: Map<string, number>;
  cut: boolean;
}

/** Something that was deleted may have no name left. */
const named = (n: WebNode): WebNode => (n.name ? n : { ...n, name: `Deleted ${wordsOf(n.kind).one.toLowerCase()}` });

/** In the order of the references, so that the same items always give the same picture. */
export function networkOf(answer: WebAnswer): Network {
  const nodes = answer.nodes.map(named).sort((a, b) => compareOrdinal(a.ref, b.ref));
  const at = new Map(nodes.map((n, i) => [n.ref, i]));
  const links = answer.edges.filter((e) => at.has(e.from) && at.has(e.to));
  const pairs = links.map((e): Pair => [at.get(e.from)!, at.get(e.to)!]);
  const beside = nodes.map((): number[] => []);
  pairs.forEach(([a, b], i) => {
    beside[a]!.push(i);
    beside[b]!.push(i);
  });
  const items = nodes.map((n, i): Item => ({ ...n, links: beside[i]!.length }));
  const byLinks = items.map((_, i) => i).sort((a, b) => items[b]!.links - items[a]!.links || compareNames(items[a]!.name, items[b]!.name) || a - b);
  return { items, links, pairs, beside, byLinks, at, cut: answer.cut };
}

/** The item at the other end of a link. */
export const across = ({ pairs }: Network, link: number, item: number) => (pairs[link]![0] === item ? pairs[link]![1] : pairs[link]![0]);

export const neighbors = (net: Network, item: number): Set<number> => new Set([item, ...net.beside[item]!.map((l) => across(net, l, item))]);

export interface Reached {
  /** The items in the order they are reached, how far each is, and the link that leads to it. */
  list: number[];
  far: Map<number, number>;
  by: Map<number, number>;
}

/** The items within some steps of one. Those of hidden types are not passed through. */
export function reach(net: Network, start: number, most: number, off: ReadonlySet<string>): Reached {
  const out: Reached = { list: [start], far: new Map([[start, 0]]), by: new Map() };
  for (const i of out.list) {
    const far = out.far.get(i)!;
    if (far >= most) break;
    for (const l of net.beside[i]!) {
      const next = across(net, l, i);
      if (out.far.has(next) || off.has(net.items[next]!.kind)) continue;
      out.far.set(next, far + 1);
      out.by.set(next, l);
      out.list.push(next);
    }
  }
  return out;
}

export interface Connection {
  /** The items from one end to the other, and the links between them. */
  items: number[];
  links: number[];
}

/** A shortest connection between two items, or null. */
export function connect(net: Network, from: number, to: number): Connection | null {
  const { by, far } = reach(net, from, Infinity, new Set());
  if (!far.has(to)) return null;
  const out: Connection = { items: [to], links: [] };
  for (let i = to; i !== from; ) {
    const link = by.get(i)!;
    i = across(net, link, i);
    out.links.unshift(link);
    out.items.unshift(i);
  }
  return out;
}

export interface Topic {
  id: number;
  name: string;
  /** The most linked item, whose reference stands for the topic in an address. */
  key: string;
  items: number[];
  /** Groups of two or three items that are linked with nothing else. */
  small: boolean;
}

export const SMALL = "small";
const SMALL_NAME = "Small groups";

/** Knowledge is written in words, where a table has only the name of a table. */
const SAYS = 0.5;

/** The item a topic is named after: the one with the most links, or knowledge that has at least half as many. */
function namesake({ items }: Network, members: number[], links: number[]): number {
  const most = (list: number[]) => list.reduce((best, i) => (links[i]! > links[best]! ? i : best), list[0]!);
  const all = most(members);
  const knowledge = members.filter((i) => markOf(items[i]!.kind).family === 0);
  const best = knowledge.length ? most(knowledge) : all;
  return links[best]! >= links[all]! * SAYS ? best : all;
}

/** The topics, the largest first. */
export function topicsIn(net: Network, { of, count, small }: Layout): Topic[] {
  const inside = net.items.map(() => 0);
  for (const [a, b] of net.pairs) {
    if (of[a] !== of[b]) continue;
    inside[a]! += 1;
    inside[b]! += 1;
  }
  const members = Array.from({ length: count }, (): number[] => []);
  net.byLinks.forEach((i) => { if (of[i] !== LOOSE) members[of[i]!]!.push(i); });
  const used = new Set<string>();
  return members.map((items, id) => {
    if (small && id === count - 1) return { id, name: SMALL_NAME, key: SMALL, items, small: true };
    const standing = items.filter((i) => net.items[i]!.state !== "deleted" && !used.has(net.items[i]!.name));
    const first = namesake(net, standing.length ? standing : items, inside);
    const { name, ref } = net.items[first]!;
    used.add(name);
    return { id, name, key: ref, items, small: false };
  });
}

/** The other topics one is linked with, the most linked first. */
export function besideTopic(net: Network, of: number[], topic: number): [topic: number, links: number][] {
  const n = new Map<number, number>();
  for (const [a, b] of net.pairs) {
    const [p, q] = [of[a]!, of[b]!];
    if (p === q || (p !== topic && q !== topic)) continue;
    const other = p === topic ? q : p;
    n.set(other, (n.get(other) ?? 0) + 1);
  }
  return [...n].sort((a, b) => b[1] - a[1] || a[0] - b[0]);
}

/** How many items there are of each type, in the order of the legend. */
export function countKinds(items: { kind: string }[]): { kind: string; count: number }[] {
  const n = new Map<string, number>();
  for (const { kind } of items) n.set(kind, (n.get(kind) ?? 0) + 1);
  return [...n].map(([kind, count]) => ({ kind, count })).sort((a, b) => kindOrder(a.kind) - kindOrder(b.kind));
}
