import type { FlowNode, FlowRole } from "./graph";

// How a step's card is worded and sized on an automation's tile (#1906).

// ROLE_COLOR is the bar color for each role, from the portal's chart palette so
// it follows the light and dark themes.
export const ROLE_COLOR: Record<FlowRole, string> = {
  input: "hsl(var(--chart-5))",
  reads: "hsl(var(--chart-1))",
  writes: "hsl(var(--chart-2))",
  output: "hsl(var(--chart-3))",
};

// Card geometry, in CSS pixels at zoom 1.
export const CARD_WIDTH = 250;
const CARD_HEAD = 34;
const LINE_HEIGHT = 17;
const CHIP_ROW = 24;
const CARD_PAD = 6;
const MAX_DETAIL_LINES = 4;

// Fonts the card text is measured and drawn in.
export const FONT_TITLE = "600 13px ui-sans-serif, system-ui, -apple-system, Segoe UI, sans-serif";
const FONT_BODY = "12px ui-sans-serif, system-ui, -apple-system, Segoe UI, sans-serif";
export const FONT_MONO = "11.5px ui-monospace, SF Mono, Menlo, Consolas, monospace";

interface CardLine {
  text: string;
  font: string;
  mono: boolean;
  muted: boolean;
}

interface CardText {
  lines: CardLine[];
  chips: string[];
}

// purposeShort drops the "Script name: " prefix authors put on every purpose
// in a script, which the card is already inside.
export function purposeShort(purpose: string | undefined): string {
  if (!purpose) return "";
  const i = purpose.indexOf(": ");
  return i > 0 && i <= 48 ? purpose.slice(i + 2) : purpose;
}

// cardText is what a card says below its title: the author's purpose, the
// operation or path, the tables and keys it touches, and the chips for the
// helper it runs through and the loop it repeats in.
export function cardText(n: FlowNode): CardText {
  const lines: CardLine[] = [];
  const purpose = purposeShort(n.purpose);
  if (purpose) lines.push({ text: purpose, font: FONT_BODY, mono: false, muted: false });
  const plainSubtitle = n.kind === "state" || n.kind === "save_state";
  if (n.subtitle) {
    lines.push({
      text: n.subtitle,
      font: plainSubtitle ? FONT_BODY : FONT_MONO,
      mono: !plainSubtitle,
      muted: plainSubtitle,
    });
  }
  for (const d of n.detail.slice(0, MAX_DETAIL_LINES)) {
    lines.push({ text: d, font: FONT_MONO, mono: true, muted: true });
  }
  const chips: string[] = [];
  if (n.wrapper) chips.push(`${n.wrapper}()`);
  const loop = n.loops[n.loops.length - 1];
  if (loop) chips.push(`↻ ${loop.replace(/^for /, "")}`);
  return { lines, chips };
}

export function cardHeight(n: FlowNode): number {
  const { lines, chips } = cardText(n);
  return CARD_HEAD + lines.length * LINE_HEIGHT + (chips.length ? CHIP_ROW : 0) + CARD_PAD;
}

// Text measurement. A canvas measures exactly; where there is none (a test
// runner's DOM has no canvas) an average glyph width stands in, which only
// changes where a long line is cut.
let measureCtx: CanvasRenderingContext2D | null | undefined;
function hasCanvas(): boolean {
  return typeof document !== "undefined" && !/jsdom/i.test(navigator.userAgent);
}
export function textWidth(text: string, font: string): number {
  if (measureCtx === undefined) {
    measureCtx = hasCanvas() ? document.createElement("canvas").getContext("2d") : null;
  }
  if (measureCtx) {
    measureCtx.font = font;
    return measureCtx.measureText(text).width;
  }
  const px = Number(/(\d+(?:\.\d+)?)px/.exec(font)?.[1] ?? 12);
  return text.length * px * 0.58;
}

// fitText cuts text to the width it is drawn in, marking the cut.
export function fitText(text: string, maxWidth: number, font: string): string {
  if (textWidth(text, font) <= maxWidth) return text;
  let lo = 0;
  let hi = text.length;
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1;
    if (textWidth(text.slice(0, mid) + "…", font) <= maxWidth) lo = mid;
    else hi = mid - 1;
  }
  return text.slice(0, lo) + "…";
}

// roundedPath draws an orthogonal route with rounded corners.
export function roundedPath(points: Array<{ x: number; y: number }>, radius = 8): string {
  const [start, ...rest] = points;
  if (!start) return "";
  let d = `M${start.x},${start.y}`;
  let prev = start;
  rest.forEach((c, i) => {
    const next = rest[i + 1];
    if (!next) {
      d += ` L${c.x},${c.y}`;
      return;
    }
    const r = Math.min(
      radius,
      Math.hypot(c.x - prev.x, c.y - prev.y) / 2,
      Math.hypot(next.x - c.x, next.y - c.y) / 2,
    );
    const inX = Math.sign(c.x - prev.x);
    const inY = Math.sign(c.y - prev.y);
    const outX = Math.sign(next.x - c.x);
    const outY = Math.sign(next.y - c.y);
    d += ` L${c.x - inX * r},${c.y - inY * r} Q${c.x},${c.y} ${c.x + outX * r},${c.y + outY * r}`;
    prev = c;
  });
  return d;
}
