// Finding words in a text, as every block of code and every editor does it.

export interface Found {
  /** The line, counted from 0. */
  line: number;
  from: number;
  to: number;
}

const literally = (words: string) => new RegExp(words.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"), "gi");

/** Every place of the words in one text, whatever their capitals. */
export function placesIn(text: string, words: string): { from: number; to: number }[] {
  if (!words) return [];
  return [...text.matchAll(literally(words))].map((m) => ({ from: m.index, to: m.index + m[0].length }));
}

/** Every place of the words, line by line. */
export function findInLines(lines: string[], words: string): Found[] {
  return words ? lines.flatMap((text, line) => placesIn(text, words).map((p) => ({ line, ...p }))) : [];
}

export interface Paint {
  text: string;
  kind: "plain" | "remark" | "string";
}

// A text in quotes, or a remark to the end of its line. The second is not the
// middle of an address, so it needs a space or the line's start before it.
const COLORED = /("[^"\n]*"|'[^'\n]*')|((?:^|(?<=\s))(?:#|--|\/\/).*$)/g;

/** One line of code in the few colors it has: remarks and texts. */
export function paint(line: string): Paint[] {
  const out: Paint[] = [];
  let at = 0;
  for (const m of line.matchAll(COLORED)) {
    if (m.index > at) out.push({ text: line.slice(at, m.index), kind: "plain" });
    out.push({ text: m[0], kind: m[1] === undefined ? "remark" : "string" });
    at = m.index + m[0].length;
  }
  if (at < line.length) out.push({ text: line.slice(at), kind: "plain" });
  return out;
}
