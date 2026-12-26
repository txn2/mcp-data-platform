import { markOf, outline, wordsOf } from "./kinds";
import type { Layout } from "./layout";
import { NARROW, type Kind } from "./camera";
import type { Connection, Network, Topic } from "./network";
import type { Grid, Places } from "./places";
import { LOOSE } from "./topics";

// Draws the network on a canvas. Nothing here moves by itself: it is drawn
// again when the reader moves it, selects something or changes the view.

/** What is drawn, apart from where the reader has moved it to. */
export interface Scene {
  net: Network;
  layout: Layout;
  topics: Topic[];
  places: Places;
  kind: Kind;
  center: number;
  selected: number;
  topic: number;
  connection: Connection | null;
  /** What is brought forward, and the links that are; null for everything. */
  lit: ReadonlySet<number> | null;
  litLinks: ReadonlySet<number> | null;
}

export interface Camera { x: number; y: number; k: number }

export interface Look {
  background: string;
  text: string;
  quiet: string;
  line: string;
  accent: string;
  error: string;
  families: string[];
  font: string;
}

export interface Sheet {
  g: CanvasRenderingContext2D;
  width: number;
  height: number;
  camera: Camera;
  look: Look;
  hover: number;
}

/** A title that can be pressed, and its corners on the screen. */
export interface TitleBox { topic: number; box: Box }
type Box = [left: number, top: number, right: number, bottom: number];

/** A few lines are plain, thousands are fainter each. */
const MANY = 3000;
const FEW = 60;
/** Lines are drawn in short bundles, so that crossing ones add up a little. */
const BUNDLE = 12;
const MOST_NAMES = { network: 60, type: 60, around: 170 };
const LONGEST = 34;
/** The sizes of the name of a topic and of an item, in pixels. */
const TITLE = 13;
const NAME = 12;
const TITLE_GAP = 7;
/** A name keeps this far from the edge of the drawing. */
const EDGE = 4;
const SHORT = 22;
/** From this zoom on, an item has its name also where its topic has the same. */
const CLOSE = 1.6;

/** The size of an item in the drawing, before the zoom. */
export const radius = (links: number) => 1.5 + links ** 0.58 * 0.68;
export const zoomed = (k: number) => Math.sqrt(k);

export const onScreen = (places: Places, { x, y, k }: Camera, i: number): [number, number] => [places.x[i]! * k + x, places.y[i]! * k + y];

/** The two bends of a link: none in the network, between the columns by type, toward the center around one item. */
function bends({ kind, places, net }: Scene, link: number): [number, number, number, number] {
  const [p, q] = net.pairs[link]!;
  const [ax, ay, bx, by] = [places.x[p]!, places.y[p]!, places.x[q]!, places.y[q]!];
  if (kind === "around") return [ax * 0.85, ay * 0.85, bx * 0.85, by * 0.85];
  if (kind === "network") return [ax, ay, bx, by];
  const gap = places.grid!.gap;
  const middle = (ax + bx) / 2 + (Math.abs(ax - bx) < gap * 0.5 ? gap * 0.3 : 0);
  return [middle, ay, middle, by];
}

function trace(sheet: Sheet, scene: Scene, link: number) {
  const { g, camera: { x, y, k } } = sheet;
  const [p, q] = scene.net.pairs[link]!;
  const [ax, ay] = onScreen(scene.places, sheet.camera, p);
  const [bx, by] = onScreen(scene.places, sheet.camera, q);
  g.moveTo(ax, ay);
  if (scene.kind === "network") return g.lineTo(bx, by);
  const c = bends(scene, link);
  g.bezierCurveTo(c[0] * k + x, c[1] * k + y, c[2] * k + x, c[3] * k + y, bx, by);
}

const isDrawn = ({ net, places: { on } }: Scene, link: number) => Boolean(on[net.pairs[link]![0]] && on[net.pairs[link]![1]]);

const FAINT = { around: 0.45, type: 0.12, network: 0.22 };

function faintness({ kind, lit, net }: Scene): number {
  const thin = net.links.length > MANY ? 0.6 : 1;
  if (lit) return 0.07 * thin;
  return (kind === "network" && net.items.length < FEW ? 0.55 : FAINT[kind]) * thin;
}

function paintLinks(sheet: Sheet, scene: Scene) {
  const { g, look } = sheet;
  g.lineWidth = scene.kind === "around" ? 0.9 : 0.6;
  g.globalAlpha = faintness(scene);
  g.strokeStyle = look.quiet;
  g.beginPath();
  let n = 0;
  scene.net.pairs.forEach((_, link) => {
    if (!isDrawn(scene, link) || scene.litLinks?.has(link)) return;
    trace(sheet, scene, link);
    n += 1;
    if (n % BUNDLE) return;
    g.stroke();
    g.beginPath();
  });
  g.stroke();
}

/** How the links that are brought forward look: of a connection, of a topic, of an item. */
function litLook({ connection, topic }: Scene, look: Look) {
  if (connection) return { alpha: 1, width: 1.6, color: look.accent };
  if (topic >= 0) return { alpha: 0.42, width: 0.7, color: look.quiet };
  return { alpha: 0.85, width: 1, color: look.accent };
}

function paintLit(sheet: Sheet, scene: Scene) {
  const { g } = sheet;
  const { alpha, width, color } = litLook(scene, sheet.look);
  g.globalAlpha = alpha;
  g.lineWidth = width;
  g.strokeStyle = g.fillStyle = color;
  for (const link of scene.litLinks ?? []) {
    if (!isDrawn(scene, link)) continue;
    g.beginPath();
    trace(sheet, scene, link);
    g.stroke();
    if (scene.topic < 0) arrow(sheet, scene, link);
  }
}

/** Its point lies on the edge of what is mentioned, read or made. */
function arrow({ g, camera }: Sheet, scene: Scene, link: number) {
  const [from, to] = scene.net.pairs[link]!;
  const [x, y] = onScreen(scene.places, camera, to);
  const [, , cx, cy] = bends(scene, link);
  const [px, py] = scene.kind === "network" ? onScreen(scene.places, camera, from) : [cx * camera.k + camera.x, cy * camera.k + camera.y];
  const a = Math.atan2(y - py, x - px);
  const edge = radius(scene.net.items[to]!.links) * zoomed(camera.k) + 3;
  const [hx, hy] = [x - Math.cos(a) * edge, y - Math.sin(a) * edge];
  g.beginPath();
  g.moveTo(hx, hy);
  g.lineTo(hx - Math.cos(a - 0.4) * 7, hy - Math.sin(a - 0.4) * 7);
  g.lineTo(hx - Math.cos(a + 0.4) * 7, hy - Math.sin(a + 0.4) * 7);
  g.fill();
}

const MARGIN = 20;
const isNear = ({ width, height }: Sheet, x: number, y: number, by = MARGIN) => x > -by && y > -by && x < width + by && y < height + by;

/** A deleted item has only an outline, in dashes. */
function fillItem({ g, look }: Sheet, { kind, state }: { kind: string; state?: string }, path: Path2D) {
  const { family, full } = markOf(kind);
  const deleted = state === "deleted";
  const color = deleted ? look.error : look.families[family]!;
  g.lineWidth = 1.6;
  g.strokeStyle = look.background;
  g.stroke(path);
  g.fillStyle = full && !deleted ? color : look.background;
  g.fill(path);
  if (full && !deleted) return;
  g.strokeStyle = color;
  g.lineWidth = 1.2;
  g.setLineDash(deleted ? [3, 2.5] : []);
  g.stroke(path);
  g.setLineDash([]);
}

function paintItem(sheet: Sheet, { net, places, lit, selected }: Scene, i: number) {
  const { g, camera, hover } = sheet;
  const [x, y] = onScreen(places, camera, i);
  if (!isNear(sheet, x, y)) return;
  const item = net.items[i]!;
  const r = radius(item.links) * zoomed(camera.k);
  g.globalAlpha = lit && !lit.has(i) ? 0.2 : 1;
  fillItem(sheet, item, new Path2D(outline(markOf(item.kind).shape, x, y, r)));
  if (i === selected || i === hover) paintRing(sheet, x, y, r + 4);
}

function paintRing({ g, look }: Sheet, x: number, y: number, r: number) {
  g.strokeStyle = look.text;
  g.lineWidth = 1.2;
  g.beginPath();
  g.arc(x, y, r, 0, 7);
  g.stroke();
}

/** The sign of a type, without what is special about one item. */
function paintSign({ g, look }: Sheet, kind: string, x: number, y: number) {
  const { family, shape, full } = markOf(kind);
  const path = new Path2D(outline(shape, x, y, 4.6));
  g.globalAlpha = 1;
  g.lineWidth = 1.4;
  g.strokeStyle = g.fillStyle = look.families[family]!;
  if (full) g.fill(path);
  g.stroke(path);
}

/** Text with a rim in the color of the page, so that lines behind it do not disturb it. */
function write({ g, look }: Sheet, text: string, [x, y]: [number, number], color: string, alpha = 1) {
  g.globalAlpha = alpha;
  g.lineJoin = "round";
  g.lineWidth = 4;
  g.strokeStyle = look.background;
  g.strokeText(text, x, y);
  g.fillStyle = color;
  g.fillText(text, x, y);
}

const font = ({ look }: Sheet, weight: number, size: number) => `${weight} ${size}px ${look.font}`;

/** Keeps texts from lying over each other. */
class Room {
  private readonly taken: Box[] = [];
  take(x: number, y: number, width: number, height: number): boolean {
    const box: Box = [x - 3, y - 2, x + width + 3, y + height + 2];
    if (this.taken.some((t) => box[0] < t[2] && box[2] > t[0] && box[1] < t[3] && box[3] > t[1])) return false;
    this.taken.push(box);
    return true;
  }
}

const shorten = (name: string, most = LONGEST) => (name.length > most ? `${name.slice(0, most - 1)}…` : name);

const shortenFor = (width: number, name: string) => shorten(name, width < NARROW ? SHORT : LONGEST);

/** Where a topic is on the screen: its middle, its upper and its lower edge. */
function extent({ places }: Scene, { items }: Topic, { x, y, k }: Camera): [middle: number, top: number, bottom: number] | undefined {
  const shown = items.filter((i) => places.on[i]);
  if (!shown.length) return undefined;
  const ys = shown.map((i) => places.y[i]!);
  return [(shown.reduce((sum, i) => sum + places.x[i]!, 0) / shown.length) * k + x, Math.min(...ys) * k + y, Math.max(...ys) * k + y];
}

/** The names of the topics over them, the larger ones first. Where another name is, under it. */
function paintTopics(sheet: Sheet, scene: Scene, room: Room): TitleBox[] {
  const { g, camera, look, width } = sheet;
  g.font = font(sheet, 600, TITLE);
  g.textAlign = "center";
  const out: TitleBox[] = [];
  for (const topic of scene.topics) {
    const at = extent(scene, topic, camera);
    if (!at || !isNear(sheet, at[0], at[1])) continue;
    const text = shortenFor(width, topic.name);
    const half = g.measureText(text).width / 2;
    const x = Math.max(half + EDGE, Math.min(width - half - EDGE, at[0]));
    const y = [at[1] - TITLE - TITLE_GAP, at[1] - TITLE * 2 - TITLE_GAP - 4, at[2] + TITLE_GAP].find((to) => room.take(x - half, to, half * 2, TITLE));
    if (y === undefined) continue;
    out.push({ topic: topic.id, box: [x - half, y, x + half, y + TITLE] });
    write(sheet, text, [x, y], look.text, scene.lit && scene.topic !== topic.id ? 0.45 : 1);
  }
  paintLoose(sheet, scene, room);
  return out;
}

function paintLoose(sheet: Sheet, { layout, places, lit }: Scene, room: Room) {
  const first = layout.of.findIndex((t, i) => t === LOOSE && places.on[i]);
  if (first < 0 || sheet.camera.k < 0.3) return;
  const { g, look } = sheet;
  g.font = font(sheet, 500, NAME);
  g.textAlign = "left";
  const [x, y] = onScreen(places, sheet.camera, first);
  if (room.take(x - 6, y - 26, g.measureText(NOT_LINKED).width, NAME)) write(sheet, NOT_LINKED, [x - 6, y - 26], look.quiet, lit ? 0.4 : 0.9);
}

const NOT_LINKED = "No links";

/** Which items are named, the ones that have to be first. The name of a topic is not written a second time. */
function toName({ center, selected, connection, lit, net, kind, topics }: Scene, hover: number, k: number): { must: Set<number>; all: number[] } {
  const must = new Set([center, selected, hover, ...(connection?.items ?? [])].filter((i) => i >= 0));
  const rest = lit && !connection ? net.byLinks.filter((i) => lit.has(i)) : net.byLinks;
  const said = new Set(kind === "network" && !lit && k < CLOSE ? topics.map((t) => net.at.get(t.key)) : []);
  return { must, all: [...must, ...rest.filter((i) => !must.has(i) && !said.has(i))] };
}

/** Further out only the items with the most links have room for a name. */
function hasRoom({ kind, lit, net }: Scene, k: number, links: number): boolean {
  if (kind === "around" || lit || net.items.length <= FEW) return true;
  return Math.sqrt(links) * k >= (kind === "type" ? 6 : 2.9);
}

/** The items that are named, as far as they are in sight. */
function named(sheet: Sheet, scene: Scene): { item: number; first: boolean }[] {
  const { camera, hover } = sheet;
  const { places, lit, net } = scene;
  const { must, all } = toName(scene, hover, camera.k);
  const end = all.findIndex((i) => !must.has(i) && !hasRoom(scene, camera.k, net.items[i]!.links));
  return all.slice(0, end < 0 ? undefined : end)
    .filter((i) => places.on[i] && (must.has(i) || !lit || lit.has(i)) && isNear(sheet, ...onScreen(places, camera, i), 0))
    .map((item) => ({ item, first: must.has(item) }));
}

function paintNames(sheet: Sheet, scene: Scene, room: Room) {
  sheet.g.textAlign = "left";
  let left = MOST_NAMES[scene.kind];
  for (const { item, first } of named(sheet, scene)) {
    if (paintName(sheet, scene, room, item, first)) left -= 1;
    if (left === 0) return;
  }
}

/** Beside the item, and where that is taken, around it. */
function spots(x: number, y: number, r: number, width: number, before: boolean): [number, number][] {
  const middle = y - NAME / 2 - 2;
  const [beside, other] = before ? [x - r - width, x + r] : [x + r, x - r - width];
  return [[beside, middle], [other, middle], [x - width / 2, y + r + 1], [x - width / 2, y - r - NAME - 3], [x + r, y + 10], [x + r, y - 26]];
}

type Label = [text: string, to: [number, number][], width: number];

/** Around one item the names lie outside the ring, as far as there is room. */
function besideRing(sheet: Sheet, name: string, [x, y]: [number, number], r: number, before: boolean): Label {
  const text = shortTo(sheet, shortenFor(sheet.width, name), (before ? x : sheet.width - x) - r);
  const { width } = sheet.g.measureText(text);
  return [text, spots(x, y, r, width, before), width];
}

/** A name that has to be there may lie on any side of its item. */
function besideItem({ g, width: most }: Sheet, name: string, [x, y]: [number, number], r: number, must: boolean): Label {
  const text = must ? name : shortenFor(most, name);
  const { width } = g.measureText(text);
  return [text, spots(x, y, r, width, false).slice(0, must ? undefined : 1), width];
}

function paintName(sheet: Sheet, { kind, net, places }: Scene, room: Room, i: number, must: boolean): boolean {
  const { name, links } = net.items[i]!;
  const at = onScreen(places, sheet.camera, i);
  const r = radius(links) * zoomed(sheet.camera.k) + 5;
  sheet.g.font = font(sheet, must ? 600 : 400, NAME);
  const outside = kind === "around" && !must;
  const [text, to, width] = outside ? besideRing(sheet, name, at, r, places.x[i]! < -5) : besideItem(sheet, name, at, r, must);
  const spot = to.find(([a, b]) => room.take(a, b + 1, width, NAME + 2));
  if (!spot && !must) return false;
  write(sheet, text, spot ?? to[0]!, must ? sheet.look.text : sheet.look.quiet);
  return true;
}

/** The names of the columns and rows by type, with a line between the rows. */
function paintGrid(sheet: Sheet, { topics }: Scene, { columns, rows, gap }: Grid) {
  const { g, look, camera: { x, y, k } } = sheet;
  const left = Math.max(8, x - 60 * k - 150);
  const right = (columns.length - 0.5) * gap * k + x;
  g.textBaseline = "middle";
  g.textAlign = "left";
  g.font = font(sheet, 500, TITLE);
  rows.forEach(({ topic, middle, height }, i) => {
    if (i > 0) {
      g.globalAlpha = 1;
      g.strokeStyle = look.line;
      g.lineWidth = 1;
      const line = (middle - height / 2) * k + y;
      g.beginPath();
      g.moveTo(left, line);
      g.lineTo(right, line);
      g.stroke();
    }
    write(sheet, shortTo(sheet, topics[topic]!.name, x - 60 * k - left), [left, middle * k + y], look.text);
  });
  g.textAlign = "center";
  // Where the names of the types do not fit, their signs stand instead, as over the drawing.
  const fit = Math.max(...columns.map((c) => g.measureText(wordsOf(c).many).width)) < gap * k - 8;
  columns.forEach((kind, c) => {
    const at: [number, number] = [c * gap * k + x, Math.max(TITLE, y - 14)];
    if (fit) write(sheet, wordsOf(kind).many, at, look.quiet);
    else paintSign(sheet, kind, ...at);
  });
}

/** As much of a name as fits, with a sign that there is more. */
function shortTo({ g }: Sheet, name: string, width: number): string {
  if (g.measureText(name).width <= width) return name;
  let end = name.length;
  while (end > 8 && g.measureText(`${name.slice(0, end)}…`).width > width) end -= 1;
  return `${name.slice(0, end).trimEnd()}…`;
}

/** Draws all of it, and answers where the names of the topics are. */
export function paint(sheet: Sheet, scene: Scene): TitleBox[] {
  const { g, width, height } = sheet;
  const { net, places } = scene;
  g.clearRect(0, 0, width, height);
  g.lineCap = "round";
  if (places.grid) paintGrid(sheet, scene, places.grid);
  paintLinks(sheet, scene);
  paintLit(sheet, scene);
  // The larger ones on top.
  for (let n = net.byLinks.length - 1; n >= 0; n--) if (places.on[net.byLinks[n]!]) paintItem(sheet, scene, net.byLinks[n]!);
  const room = new Room();
  g.textBaseline = "top";
  const titles = scene.kind === "network" ? paintTopics(sheet, scene, room) : [];
  paintNames(sheet, scene, room);
  g.globalAlpha = 1;
  return titles;
}
