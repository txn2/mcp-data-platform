import type { MapBounds } from "@/api/admin/hooks/mapRegions";

// The part of the world a region covers, and the part of it that is seen while
// it is drawn (#3516).

/** What the four boxes hold. */
export interface Edges {
  west: number | null;
  east: number | null;
  south: number | null;
  north: number | null;
}

export const NO_EDGES: Edges = { west: null, east: null, south: null, north: null };

export const LIMITS = { west: { min: -180, max: 180 }, east: { min: -180, max: 180 }, south: { min: -85, max: 85 }, north: { min: -85, max: 85 } };

/** The area, or null until the four edges enclose one. */
export function boundsOf({ west, east, south, north }: Edges): MapBounds | null {
  if (west === null || east === null || south === null || north === null) return null;
  const inside = Math.max(-west, east) <= 180 && Math.max(-south, north) <= 85;
  return inside && west < east && south < north ? { min_lon: west, max_lon: east, min_lat: south, max_lat: north } : null;
}

/** The part of the world that is seen: its corner and its width, in degrees. South counts up, as an SVG has it. */
export interface View {
  x: number;
  y: number;
  width: number;
}

/** Height for each degree of width. */
export const SHAPE = 0.42;
export const WORLD: View = { x: -180, y: -84, width: 360 };
const CLOSEST = 12;

const within = (n: number, min: number, max: number) => Math.max(min, Math.min(max, n));

function around(east: number, south: number, wide: number): View {
  const width = within(wide, CLOSEST, WORLD.width);
  const height = width * SHAPE;
  return { width, x: within(east - width / 2, -180, 180 - width), y: within(south - height / 2, -84, 76 - height) };
}

const middle = (b: MapBounds) => [(b.min_lon + b.max_lon) / 2, -(b.min_lat + b.max_lat) / 2] as const;

/** Closer: to the area first, with some room around it, then to its middle. */
export function closer(view: View, area: MapBounds | null): View {
  if (!area) return around(view.x + view.width / 2, view.y + (view.width * SHAPE) / 2, view.width / 2);
  const [east, south] = middle(area);
  const fits = Math.max((area.max_lon - area.min_lon) * 1.8, (area.max_lat - area.min_lat) * 4.2);
  return around(east, south, view.width === WORLD.width ? fits : view.width / 2);
}

export const farther = (view: View): View => (view.width * 2 >= WORLD.width ? WORLD : around(view.x + view.width / 2, view.y + (view.width * SHAPE) / 2, view.width * 2));

export const isClosest = (view: View) => view.width <= CLOSEST;

export interface Point {
  east: number;
  south: number;
}

/** What was drawn from one corner to the other, as exact as somebody can point. Null when it was only a press. */
export function drawn(from: Point, to: Point, view: View): Edges | null {
  const [west, east] = [Math.min(from.east, to.east), Math.max(from.east, to.east)];
  const [top, bottom] = [Math.min(from.south, to.south), Math.max(from.south, to.south)];
  const least = view.width / 150;
  if (east - west < least || bottom - top < least) return null;
  const fine = view.width < 60 ? 100 : 10;
  // + 0 so that it is never -0.
  const round = (n: number, max: number) => Math.round(within(n, -max, max) * fine) / fine + 0;
  return { west: round(west, 180), east: round(east, 180), north: round(-top, 85), south: round(-bottom, 85) };
}

/** The name of a region's file: "Sales area north" is "sales-area-north". */
export const idOf = (name: string): string =>
  name.toLowerCase().normalize("NFD").replace(/[\u0300-\u036f]/g, "").replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 63).replace(/-+$/, "");

const DETAIL: [number, string][] = [
  [1, "the world in one picture"], [3, "continents"], [5, "countries"], [6, "countries and large cities"], [8, "main roads between cities"],
  [10, "towns and main roads"], [12, "larger streets"], [13, "most streets"], [14, "every street"], [15, "every street and building"],
];

/** What a map with that detail shows. */
export function sayDetail(zoom: number): string {
  let says = DETAIL[0]![1];
  for (const [from, what] of DETAIL) if (zoom >= from) says = what;
  return says;
}
