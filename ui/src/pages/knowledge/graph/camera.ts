import type { Camera } from "./paint";
import type { Places } from "./places";

// Where the reader has moved the drawing to.

const LEAST = 0.12;
const MOST = 8;
/** A few items are not blown up to fill the drawing. */
const MOST_FIT = 2.2;

const within = (k: number) => Math.min(MOST, Math.max(LEAST, k));

export interface Size { width: number; height: number }

/** Closer or further by a factor, with one point staying where it is. */
export function zoomAt({ x, y, k }: Camera, by: number, [px, py]: [number, number]): Camera {
  const next = within(k * by);
  const f = next / k;
  return { x: px - (px - x) * f, y: py - (py - y) * f, k: next };
}

export const moved = ({ x, y, k }: Camera, dx: number, dy: number): Camera => ({ x: x + dx, y: y + dy, k });

interface Margins { left: number; top: number; right: number; bottom: number }

/** Room for the names of the topics above, and beside the items. By type, the topics are named on the left. */
const NETWORK: Margins = { left: 40, top: 58, right: 60, bottom: 40 };
const TYPES: Margins = { left: 190, top: 44, right: 50, bottom: 34 };
/** The names lie outside the ring, and the buttons above it. */
const AROUND: Margins = { left: 215, top: 72, right: 215, bottom: 56 };
/** A phone has no room to spare. */
export const NARROW = 560;

export type Kind = "network" | "type" | "around";

function marginsOf(kind: Kind, width: number): Margins {
  const m = { network: NETWORK, type: TYPES, around: AROUND }[kind];
  if (width >= NARROW) return m;
  return { ...m, left: kind === "type" ? 120 : m.left / 2, right: m.right / 3, bottom: m.bottom + 30 };
}

/** Shows these items, or all there are, as large as fits. */
export function fitted(places: Places, items: Iterable<number>, { width, height }: Size, kind: Kind): Camera {
  let [left, top, right, bottom] = [Infinity, Infinity, -Infinity, -Infinity];
  for (const i of items) {
    if (!places.on[i]) continue;
    left = Math.min(left, places.x[i]!);
    right = Math.max(right, places.x[i]!);
    top = Math.min(top, places.y[i]!);
    bottom = Math.max(bottom, places.y[i]!);
  }
  if (left > right) return { x: width / 2, y: height / 2, k: 1 };
  const m = marginsOf(kind, width);
  const [wide, high] = [Math.max(80, width - m.left - m.right), Math.max(80, height - m.top - m.bottom)];
  const k = Math.max(LEAST, Math.min(MOST_FIT, wide / Math.max(1, right - left), high / Math.max(1, bottom - top)));
  return { k, x: m.left + wide / 2 - ((left + right) / 2) * k, y: m.top + high / 2 - ((top + bottom) / 2) * k };
}
