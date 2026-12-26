import { forceCollide, forceLink, forceManyBody, forceSimulation, forceX, forceY, type SimulationLinkDatum, type SimulationNodeDatum } from "d3-force";

import { LOOSE, topicsOf, type Pair, type Topics } from "./topics";

// Where each item is in the network: first the topics as discs beside what they
// are linked with, then the items inside them. d3's forces hold no chance of
// their own, so the same network gives the same picture.

export interface Layout extends Topics {
  x: Float32Array;
  y: Float32Array;
}

interface Point extends SimulationNodeDatum { x: number; y: number; r: number; d: number; t: number }
type Line = SimulationLinkDatum<Point> & { source: Point; target: Point; w: number };

/** How much wider than high, so that it fills a screen. */
const WIDE = 1.75;
/** The angle that spreads points evenly around a center. */
const TURN = 2.39996;
/** How long the items may move: shorter where there are many. */
const ticksFor = (items: number) => Math.round(Math.min(300, Math.max(90, 160_000 / Math.max(1, items))));

const run = (points: Point[]) => forceSimulation(points).stop();

/** How strongly two topics are linked, by "smaller,larger". */
function between(of: number[], links: readonly Pair[]): Map<string, number> {
  const out = new Map<string, number>();
  for (const [a, b] of links) {
    const [p, q] = [of[a]!, of[b]!].sort((m, n) => m - n) as [number, number];
    if (p !== q) out.set(`${p},${q}`, (out.get(`${p},${q}`) ?? 0) + 1);
  }
  return out;
}

/** The topics, each as a disc with room for its items. */
function discs({ of, count }: Topics, links: readonly Pair[]): Point[] {
  const sizes = new Array<number>(count).fill(0);
  for (const t of of) if (t !== LOOSE) sizes[t]! += 1;
  const points = sizes.map((n, t): Point => ({ t, d: 0, r: 22 + 13.5 * Math.sqrt(n), x: Math.cos(t * TURN) * 60 * Math.sqrt(t + 1), y: Math.sin(t * TURN) * 45 * Math.sqrt(t + 1) }));
  const lines = [...between(of, links)].map(([key, w]): Line => {
    const [p, q] = key.split(",").map(Number) as [number, number];
    return { source: points[p]!, target: points[q]!, w };
  });
  run(points)
    .force("room", forceCollide<Point>((d) => d.r + 10).strength(1))
    .force("x", forceX(0).strength(0.03)).force("y", forceY(0).strength(0.11))
    .force("links", forceLink<Point, Line>(lines).distance((l) => l.source.r + l.target.r + 20).strength((l) => Math.min(0.5, l.w / 60)))
    .tick(300);
  widen(points);
  return points;
}

/** Spreads the discs to the shape of a screen and closes the gaps again. */
function widen(points: Point[]) {
  if (points.length < 4) return;
  const spread = (k: "x" | "y") => Math.max(...points.map((d) => d[k] + d.r)) - Math.min(...points.map((d) => d[k] - d.r));
  const by = Math.sqrt((WIDE * spread("y")) / spread("x"));
  for (const d of points) Object.assign(d, { x: d.x * by, y: d.y / by, vx: 0, vy: 0 });
  run(points)
    .force("room", forceCollide<Point>((d) => d.r + 9).strength(1))
    .force("x", forceX(0).strength(0.006)).force("y", forceY(0).strength(0.02))
    .tick(200);
}

/** The items of the topics. The ones with the most links start in the middle of theirs. */
function settle(points: Point[], links: readonly Pair[], topics: Point[], at: Point[]) {
  const next = new Array<number>(topics.length).fill(0);
  for (const p of [...points].sort((a, b) => b.d - a.d)) {
    const { x, y, r } = topics[p.t]!;
    const n = next[p.t]!++;
    const out = Math.min(r * 0.9, 9 * Math.sqrt(n));
    Object.assign(p, { x: x + Math.cos(n * TURN) * out, y: y + Math.sin(n * TURN) * out });
  }
  const lines = links.map(([a, b]): Line => ({ source: at[a]!, target: at[b]!, w: 1 }));
  const same = (l: Line) => l.source.t === l.target.t;
  run(points)
    .alphaDecay(1 - 0.001 ** (1 / ticksFor(points.length)))
    .force("links", forceLink<Point, Line>(lines).distance((l) => (same(l) ? 24 : 120)).strength((l) => (same(l) ? 0.5 / Math.sqrt(Math.min(l.source.d, l.target.d)) : 0.008)))
    .force("apart", forceManyBody<Point>().strength((p) => -26 - p.d * 1.6).distanceMax(170).theta(1.1))
    .force("room", forceCollide<Point>((p) => 3 + Math.sqrt(p.d) * 0.9))
    .force("x", forceX<Point>((p) => topics[p.t]!.x).strength(0.085)).force("y", forceY<Point>((p) => topics[p.t]!.y).strength(0.085))
    .tick(ticksFor(points.length));
}

/** Items without links lie in rows under the rest. */
function rows(loose: number[], points: Point[], { x, y }: Layout) {
  const xs = points.map((p) => p.x);
  const middle = points.length ? (Math.min(...xs) + Math.max(...xs)) / 2 : 0;
  const under = points.length ? Math.max(...points.map((p) => p.y)) + 70 : 0;
  const wide = Math.min(60, Math.max(12, Math.ceil(loose.length / 2)));
  loose.forEach((i, n) => {
    x[i] = middle - wide * 8 + (n % wide) * 17;
    y[i] = under + Math.floor(n / wide) * 17;
  });
}

export function layOut(count: number, links: readonly Pair[]): Layout {
  const topics = topicsOf(count, links);
  const out: Layout = { ...topics, x: new Float32Array(count), y: new Float32Array(count) };
  const degree = new Array<number>(count).fill(0);
  for (const i of links.flat()) degree[i]! += 1;
  const at = topics.of.map((t, i): Point => ({ t, d: degree[i]!, r: 0, x: 0, y: 0 }));
  const points = at.filter((p) => p.t !== LOOSE);
  if (points.length) settle(points, links, discs(topics, links), at);
  at.forEach((p, i) => {
    out.x[i] = p.x;
    out.y[i] = p.y;
  });
  rows(topics.of.flatMap((t, i) => (t === LOOSE ? [i] : [])), points, out);
  return out;
}
