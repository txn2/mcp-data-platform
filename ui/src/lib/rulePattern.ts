// A pattern as the platform reads it, which is Go's filepath.Match: `*` is any
// run of letters, `?` is one, `[ab]` is one of these, `\` takes the next letter
// as it is, and capitals count. None but the brackets matches a "/".

type Part =
  | { kind: "run" }
  | { kind: "one" }
  | { kind: "letter"; letter: string }
  | { kind: "set"; not: boolean; ranges: [number, number][]; text: string };

export type Pattern = { parts: Part[]; wrong?: undefined } | { parts?: undefined; wrong: string };

const OPEN = "The bracket is not closed. Write it like [ab]*.";
const EMPTY = "The brackets are empty. Write what they stand for, such as [ab]*.";
const DASH = "A dash in brackets needs a letter on both sides, such as [a-f]*.";
const SLASH_END = "A backslash at the end stands for nothing. Take it out.";

const codeOf = (letter: string) => letter.codePointAt(0) ?? 0;

/** One letter inside brackets, and where the next one starts. */
function letterInSet(text: string[], at: number, first: boolean): { code: number; next: number } | string {
  const c = text[at];
  if (c === undefined) return OPEN;
  if (c === "-") return DASH;
  if (c === "]") return first ? EMPTY : DASH;
  if (c !== "\\") return { code: codeOf(c), next: at + 1 };
  const taken = text[at + 1];
  return taken === undefined ? OPEN : { code: codeOf(taken), next: at + 2 };
}

/** What stands in brackets from `from`, the place after the "[". */
function readSet(text: string[], from: number): { part: Part; next: number } | string {
  const not = text[from] === "^";
  let at = not ? from + 1 : from;
  const ranges: [number, number][] = [];
  while (text[at] !== "]" || !ranges.length) {
    const low = letterInSet(text, at, !ranges.length);
    if (typeof low === "string") return low;
    let high = low;
    if (text[low.next] === "-") {
      const end = letterInSet(text, low.next + 1, false);
      if (typeof end === "string") return end;
      high = end;
    }
    ranges.push([low.code, high.code]);
    at = high.next;
  }
  return { part: { kind: "set", not, ranges, text: text.slice(from, at).join("") }, next: at + 1 };
}

export function readPattern(pattern: string): Pattern {
  const text = [...pattern];
  const parts: Part[] = [];
  let at = 0;
  while (at < text.length) {
    const c = text[at] as string;
    if (c === "[") {
      const set = readSet(text, at + 1);
      if (typeof set === "string") return { wrong: set };
      parts.push(set.part);
      at = set.next;
      continue;
    }
    if (c === "\\") at++;
    const letter = text[at];
    if (letter === undefined) return { wrong: SLASH_END };
    if (c === "*") parts.push({ kind: "run" });
    else if (c === "?") parts.push({ kind: "one" });
    else parts.push({ kind: "letter", letter });
    at++;
  }
  return { parts };
}

/** `*` and `?` stand for this one: a letter that is not a "/". */
const plainLetter = (letter: string | undefined) => letter !== "/";

const inSet = (set: Part & { kind: "set" }, letter: string) =>
  set.ranges.some(([low, high]) => low <= codeOf(letter) && codeOf(letter) <= high) !== set.not;

function takes(part: Part, letter: string): boolean {
  if (part.kind === "one") return plainLetter(letter);
  if (part.kind === "set") return inSet(part, letter);
  return part.kind === "letter" && part.letter === letter;
}

/** Whether the parts can be laid over all of a row of `length` places. */
function lay(parts: Part[], length: number, skip: (at: number) => boolean, take: (part: Part, at: number) => boolean): boolean {
  let reached = Array.from({ length: length + 1 }, (_, i) => i === 0);
  for (const part of parts) {
    const next: boolean[] = [];
    for (let i = 0; i <= length; i++) {
      const before = i - 1;
      next.push(part.kind === "run" ? Boolean(reached[i] || (next[before] && skip(before))) : Boolean(reached[before] && take(part, before)));
    }
    reached = next;
  }
  return Boolean(reached[length]);
}

/** A test for names. A pattern that is not one matches nothing, as on the server. */
export function matcher(pattern: string): (name: string) => boolean {
  const { parts } = readPattern(pattern);
  if (!parts) return () => false;
  return (name) => {
    const letters = [...name];
    return lay(parts, letters.length, (at) => plainLetter(letters[at]), (part, at) => takes(part, letters[at] as string));
  };
}

const canBeSlash = (part: Part) => (part.kind === "letter" || part.kind === "set") && takes(part, "/");

function covers(wide: Part, narrow: Part): boolean {
  if (narrow.kind === "run") return false;
  if (narrow.kind === "letter") return takes(wide, narrow.letter);
  if (wide.kind === "one") return !canBeSlash(narrow);
  return wide.kind === "set" && narrow.kind === "set" && wide.text === narrow.text;
}

/** Every name `narrow` can match, `wide` matches too. */
export function within(wide: string, narrow: string): boolean {
  const over = readPattern(wide).parts;
  const under = readPattern(narrow).parts;
  if (!over || !under) return false;
  const at = (i: number) => under[i] as Part;
  return lay(over, under.length, (i) => !canBeSlash(at(i)), (part, i) => covers(part, at(i)));
}
