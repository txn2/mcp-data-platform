// What changed between two texts: by line for code, by word inside a line or a
// sentence.

export type Mark = "same" | "added" | "removed";

export interface Piece {
  mark: Mark;
  text: string;
}

export interface CompareLine extends Piece {
  /** Its number in the text before, unless it was added. */
  before?: number;
  /** Its number in the text after, unless it was removed. */
  after?: number;
  /** The words of a line that was changed, not replaced. */
  words?: Piece[];
}

// The most pairs compared one by one, which takes a few milliseconds. What is
// larger is cut first, at the lines that stand once in both texts.
const MOST_PAIRS = 1_000_000;

type Span = [from: number, to: number];

/** The parts both have in the same order, compared pair by pair. */
function commonInSmall(a: string[], b: string[], [a0, a1]: Span, [b0, b1]: Span): Span[] {
  const wide = b1 - b0 + 1;
  const best = new Uint32Array((a1 - a0 + 1) * wide);
  for (let i = a1 - a0 - 1; i >= 0; i--) {
    for (let j = b1 - b0 - 1; j >= 0; j--) {
      best[i * wide + j] =
        a[a0 + i] === b[b0 + j] ? best[(i + 1) * wide + j + 1]! + 1 : Math.max(best[(i + 1) * wide + j]!, best[i * wide + j + 1]!);
    }
  }
  const out: Span[] = [];
  let i = 0;
  let j = 0;
  while (i < a1 - a0 && j < b1 - b0) {
    if (a[a0 + i] === b[b0 + j]) out.push([a0 + i++, b0 + j++]);
    else if (best[(i + 1) * wide + j]! >= best[i * wide + j + 1]!) i++;
    else j++;
  }
  return out;
}

/** Where each part that stands exactly once is. */
function once(list: string[], [from, to]: Span): Map<string, number> {
  const at = new Map<string, number>();
  for (let i = from; i < to; i++) at.set(list[i]!, at.has(list[i]!) ? -1 : i);
  for (const [text, i] of at) if (i < 0) at.delete(text);
  return at;
}

/** The longest run of pairs that go up on both sides. */
function rising(pairs: Span[]): Span[] {
  const tails: number[] = [];
  const prev: number[] = [];
  pairs.forEach(([, b], i) => {
    let lo = 0;
    let hi = tails.length;
    while (lo < hi) {
      const mid = (lo + hi) >> 1;
      if (pairs[tails[mid]!]![1] < b) lo = mid + 1;
      else hi = mid;
    }
    prev[i] = lo > 0 ? tails[lo - 1]! : -1;
    tails[lo] = i;
  });
  const out: Span[] = [];
  for (let i = tails[tails.length - 1] ?? -1; i >= 0; i = prev[i]!) out.push(pairs[i]!);
  return out.reverse();
}

function commonBetween(a: string[], b: string[], inA: Span, inB: Span): Span[] {
  let [a0, a1] = inA;
  let [b0, b1] = inB;
  const start: Span[] = [];
  const end: Span[] = [];
  while (a0 < a1 && b0 < b1 && a[a0] === b[b0]) start.push([a0++, b0++]);
  while (a0 < a1 && b0 < b1 && a[a1 - 1] === b[b1 - 1]) end.push([--a1, --b1]);
  return [...start, ...commonInside(a, b, [a0, a1], [b0, b1]), ...end.reverse()];
}

function commonInside(a: string[], b: string[], inA: Span, inB: Span): Span[] {
  const pairs = (inA[1] - inA[0]) * (inB[1] - inB[0]);
  if (pairs === 0) return [];
  if (pairs <= MOST_PAIRS) return commonInSmall(a, b, inA, inB);
  const onceB = once(b, inB);
  const fixed = rising([...once(a, inA)].flatMap(([text, i]): Span[] => (onceB.has(text) ? [[i, onceB.get(text)!]] : [])));
  // Two long texts with nothing in common: one was replaced by the other.
  if (fixed.length === 0) return [];
  const out: Span[] = [];
  let [i, j] = [inA[0], inB[0]];
  for (const [x, y] of fixed) {
    out.push(...commonBetween(a, b, [i, x], [j, y]), [x, y]);
    [i, j] = [x + 1, y + 1];
  }
  return [...out, ...commonBetween(a, b, [i, inA[1]], [j, inB[1]])];
}

/** The way from one list to the other: what stays, goes and comes, in order. */
function steps(a: string[], b: string[]): Piece[] {
  const out: Piece[] = [];
  let i = 0;
  let j = 0;
  for (const [x, y] of [...commonBetween(a, b, [0, a.length], [0, b.length]), [a.length, b.length] as Span]) {
    while (i < x) out.push({ mark: "removed", text: a[i++]! });
    while (j < y) out.push({ mark: "added", text: b[j++]! });
    if (i < a.length && j < b.length) {
      out.push({ mark: "same", text: a[i]! });
      i++;
      j++;
    }
  }
  return out;
}

const wordsOf = (text: string) => text.match(/\s+|[\p{L}\p{N}_’'-]+|[^\s\p{L}\p{N}_]/gu) ?? [];

/** What changed inside one text, word by word. */
export function compareWords(before: string, after: string): Piece[] {
  const out: Piece[] = [];
  for (const step of steps(wordsOf(before), wordsOf(after))) {
    const last = out[out.length - 1];
    if (last?.mark === step.mark) last.text += step.text;
    else out.push({ ...step });
  }
  return out;
}

const letters = (text: string) => text.replace(/\s/g, "").length;

/** Marks the words in a pair of lines, when enough of the first one stays for
 * the two to read as one line that was changed. */
function markWords(before: CompareLine, after: CompareLine) {
  const words = compareWords(before.text, after.text);
  const kept = words.reduce((n, w) => n + (w.mark === "same" ? letters(w.text) : 0), 0);
  if (kept <= letters(before.text) * 0.4) return;
  before.words = words.filter((w) => w.mark !== "added");
  after.words = words.filter((w) => w.mark !== "removed");
}

const endOf = (lines: CompareLine[], from: number, mark: Mark) => {
  let i = from;
  while (lines[i]?.mark === mark) i++;
  return i;
};

/** What changed between two texts, line by line. */
export function compareLines(before: string, after: string): CompareLine[] {
  let l = 0;
  let r = 0;
  const out = steps(before.split("\n"), after.split("\n")).map((s): CompareLine => ({
    ...s,
    ...(s.mark === "added" ? {} : { before: ++l }),
    ...(s.mark === "removed" ? {} : { after: ++r }),
  }));
  for (let i = 0; i < out.length; i++) {
    if (out[i]!.mark !== "removed") continue;
    const mid = endOf(out, i, "removed");
    const end = endOf(out, mid, "added");
    if (end - mid === mid - i) for (let k = i; k < mid; k++) markWords(out[k]!, out[k + mid - i]!);
    i = Math.max(end, mid) - 1;
  }
  return out;
}

export function countChanges(lines: CompareLine[]): { added: number; removed: number } {
  const count = (mark: Mark) => lines.reduce((n, l) => n + (l.mark === mark ? 1 : 0), 0);
  return { added: count("added"), removed: count("removed") };
}

/** The first line of each change. */
export function changePlaces(lines: CompareLine[]): number[] {
  return lines.flatMap((l, i) => (l.mark !== "same" && (lines[i - 1]?.mark ?? "same") === "same" ? [i] : []));
}

/** Lines that are shown, or lines that stay the same and are folded away. */
export interface Run {
  folded: boolean;
  from: number;
  to: number;
}

const AROUND = 3;
// Hiding fewer than this is not worth a press.
const LEAST = 4;

/** The changes with a few lines around each, and what lies between them. */
export function foldSame(lines: CompareLine[]): Run[] {
  const near = new Uint8Array(lines.length);
  lines.forEach((l, i) => {
    if (l.mark !== "same") near.fill(1, Math.max(0, i - AROUND), i + AROUND + 1);
  });
  const out: Run[] = [];
  for (let i = 0; i < lines.length; ) {
    let to = i;
    while (to < lines.length && near[to] === near[i]) to++;
    const folded = !near[i] && to - i >= LEAST;
    const last = out[out.length - 1];
    if (last && !last.folded && !folded) last.to = to;
    else out.push({ folded, from: i, to });
    i = to;
  }
  return out;
}

/** The two texts beside each other: a line, or nothing, on each side. */
export function sideBySide(lines: CompareLine[], from: number, to: number): [number | null, number | null][] {
  const out: [number | null, number | null][] = [];
  for (let i = from; i < to; ) {
    if (lines[i]!.mark === "same") {
      out.push([i, i]);
      i++;
      continue;
    }
    const mid = endOf(lines, i, "removed");
    const end = endOf(lines, mid, "added");
    for (let k = 0; k < Math.max(mid - i, end - mid); k++) out.push([i + k < mid ? i + k : null, mid + k < end ? mid + k : null]);
    i = end;
  }
  return out;
}

const SAME_AT_MOST = 260;
const KEPT_ENDS = 110;

/** Leaves out the middle of long passages that stay the same. */
export function shortenSame(words: Piece[]): { words: Piece[]; shortened: boolean } {
  let shortened = false;
  const out = words.map((w) => {
    if (w.mark !== "same" || w.text.length <= SAME_AT_MOST) return w;
    shortened = true;
    return { ...w, text: `${w.text.slice(0, KEPT_ENDS).replace(/\S*$/, "")}[…]${w.text.slice(-KEPT_ENDS).replace(/^\S*/, "")}` };
  });
  return { words: out, shortened };
}
