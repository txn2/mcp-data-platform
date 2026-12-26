// Which items belong together, worked out from the links alone (Louvain's
// method). Nothing in it is random, so the same links give the same topics.

/** A link by the places of its two items. */
export type Pair = readonly [from: number, to: number];

/** The topic of an item that is linked with nothing. */
export const LOOSE = -1;

interface Level {
  /** For each point, how strongly it is linked with each other one. */
  beside: Map<number, number>[];
  /** Links inside a point, counted from both ends. */
  within: number[];
}

const PASSES = 12;

const sum = (list: Iterable<number>) => {
  let all = 0;
  for (const n of list) all += n;
  return all;
};

function put(to: Map<number, number>, key: number, weight: number) {
  to.set(key, (to.get(key) ?? 0) + weight);
}

function firstLevel(count: number, links: readonly Pair[]): Level {
  const beside = Array.from({ length: count }, () => new Map<number, number>());
  for (const [a, b] of links) {
    put(beside[a]!, b, 1);
    put(beside[b]!, a, 1);
  }
  return { beside, within: new Array<number>(count).fill(0) };
}

/** Moves each point to the group beside it that it fits best, until none moves. */
function group({ beside, within }: Level): number[] {
  const of = beside.map((_, i) => i);
  const weight = beside.map((m, i) => sum(m.values()) + within[i]!);
  const held = [...weight];
  const all = sum(weight) || 1;
  const moveOne = (i: number): boolean => {
    const own = of[i]!;
    const toward = new Map<number, number>([[own, 0]]);
    for (const [j, w] of beside[i]!) put(toward, of[j]!, w);
    held[own]! -= weight[i]!;
    const fit = (g: number) => toward.get(g)! - (held[g]! * weight[i]!) / all;
    let best = own;
    for (const g of toward.keys()) if (fit(g) > fit(best) + 1e-9) best = g;
    held[best]! += weight[i]!;
    of[i] = best;
    return best !== own;
  };
  for (let pass = 0; pass < PASSES; pass++) if (!of.map((_, i) => moveOne(i)).includes(true)) break;
  return of;
}

/** Numbers without gaps, in the order they first appear. */
function renumber(of: number[]): number[] {
  const at = new Map<number, number>();
  return of.map((g) => at.get(g) ?? at.set(g, at.size).size - 1);
}

/** Each group as one point, for the next round. */
function shrink({ beside, within }: Level, of: number[]): Level {
  const count = Math.max(...of) + 1;
  const next: Level = { beside: Array.from({ length: count }, () => new Map()), within: new Array<number>(count).fill(0) };
  beside.forEach((m, i) => {
    const g = of[i]!;
    next.within[g]! += within[i]!;
    for (const [j, w] of m) {
      if (of[j] === g) next.within[g]! += w;
      else put(next.beside[g]!, of[j]!, w);
    }
  });
  return next;
}

function groups(count: number, links: readonly Pair[]): number[] {
  let level = firstLevel(count, links);
  let of = Array.from({ length: count }, (_, i) => i);
  for (;;) {
    const next = renumber(group(level));
    of = of.map((g) => next[g]!);
    if (Math.max(...next) + 1 === level.beside.length) return of;
    level = shrink(level, next);
  }
}

const sizes = (of: number[]) => {
  const n = new Map<number, number>();
  for (const g of of) put(n, g, 1);
  return n;
};

/** Below this a group is no topic of its own. In a small network two items are enough. */
const least = (linked: number) => (linked < 40 ? 2 : 4);

/** A few items that are linked with a larger group join it. */
function join(of: number[], links: readonly Pair[], few: number) {
  const n = sizes(of);
  const small = [...n].filter(([, size]) => size < few).sort((a, b) => a[1] - b[1] || a[0] - b[0]);
  for (const [g] of small) {
    const toward = new Map<number, number>();
    for (const [a, b] of links) {
      if (of[a] === g && of[b] !== g) put(toward, of[b]!, 1);
      if (of[b] === g && of[a] !== g) put(toward, of[a]!, 1);
    }
    const into = [...toward].sort((a, b) => b[1] - a[1] || n.get(b[0])! - n.get(a[0])! || a[0] - b[0])[0];
    if (into) of.forEach((was, i) => { if (was === g) of[i] = into[0]; });
  }
}

export interface Topics {
  /** The topic of each item, the largest being 0, and LOOSE for one without links. */
  of: number[];
  count: number;
  /** The last topic holds groups of two or three items that are linked with nothing else. */
  small: boolean;
}

export function topicsOf(count: number, links: readonly Pair[]): Topics {
  if (count === 0) return { of: [], count: 0, small: false };
  const linked = new Set(links.flat());
  const few = least(linked.size);
  const raw = groups(count, links);
  join(raw, links, few);
  const n = sizes(raw.filter((_, i) => linked.has(i)));
  const large = [...n].filter(([, size]) => size >= few).sort((a, b) => b[1] - a[1] || a[0] - b[0]);
  const at = new Map(large.map(([g], i) => [g, i]));
  const of = raw.map((g, i) => (linked.has(i) ? (at.get(g) ?? large.length) : LOOSE));
  const small = of.includes(large.length);
  return { of, count: large.length + Number(small), small };
}
