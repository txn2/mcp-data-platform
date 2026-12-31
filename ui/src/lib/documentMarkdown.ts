// What the buttons of the Markdown editor do to a text. Each takes the text
// with what is selected in it and gives both back, so nothing here knows about
// an editor.

export interface Writing {
  text: string;
  from: number;
  to: number;
}

const FENCE = /```[^\n]*\n[\s\S]*?\n```/gm;
const BLOCK = /```[^\n]*\n[\s\S]*?\n```|(?:^\|.*(?:\n|$))+/gm;
const PICTURE = /!\[[^\]\n]*\]\([^)\n]*\)/gm;
/** Code, pictures and links: nothing is written into the middle of them. */
const SOLID = /```[^\n]*\n[\s\S]*?\n```|!?\[[^\]\n]*\]\([^)\n]*\)/gm;
/** The same, with tables and words between marks. */
const WHOLE = /```[^\n]*\n[\s\S]*?\n```|(?:^\|.*(?:\n|$))+|!?\[[^\]\n]*\]\([^)\n]*\)|\*{1,3}[^\s*][^*\n]*\*{1,3}|`[^`\n]+`/gm;

/** The end of the part that `at` is inside, or `at` itself. */
function past(text: string, at: number, parts: RegExp): number {
  for (const m of text.matchAll(parts)) {
    const end = m.index + m[0].replace(/\n$/, "").length;
    if (at > m.index && at < end) return end;
  }
  return at;
}

const inside = (text: string, at: number, parts: RegExp) => past(text, at, parts) !== at;

/** Writes words over a part of the text, and selects `start` to `end` of them. */
function put({ text, from, to }: Writing, words: string, start = 0, end = words.length): Writing {
  return { text: text.slice(0, from) + words + text.slice(to), from: from + start, to: from + end };
}

/** Puts a block on lines of its own, after what the cursor is in. */
function putBlock({ text, to }: Writing, block: string, start: number, end: number): Writing {
  const at = past(text, to, WHOLE);
  const before = text.slice(0, at);
  let gap = "\n\n";
  if (!before.trim() || before.endsWith("\n\n")) gap = "";
  else if (before.endsWith("\n")) gap = "\n";
  return put({ text, from: at, to: at }, gap + block + (text[at] === "\n" ? "" : "\n"), gap.length + start, gap.length + end);
}

/** What is selected, without the spaces around it. */
function trimmed({ text, from, to }: Writing): Writing {
  while (to > from && /\s/.test(text[to - 1] ?? "")) to--;
  while (from < to && /\s/.test(text[from] ?? "")) from++;
  return { text, from, to };
}

/** Whether what comes before is this mark. Three stars are bold and italic at once. */
function markedBefore(text: string, from: number, mark: string): boolean {
  const stars = /\*+$/.exec(text.slice(0, from))?.[0].length ?? 0;
  if (mark === "*") return stars === 1 || stars === 3;
  if (mark === "**") return stars >= 2;
  return text.slice(from - mark.length, from) === mark;
}

/** The words between marks are selected: the marks come off. */
function marksAround({ text, from, to }: Writing, mark: string, word: string): Writing | null {
  const n = mark.length;
  if (from === to || !markedBefore(text, from, mark) || text.slice(to, to + n) !== mark) return null;
  const words = text.slice(from, to);
  return put({ text, from: from - n, to: to + n }, words === word ? "" : words);
}

const isMarked = (words: string, mark: string) =>
  words.length > 2 * mark.length && words.startsWith(mark) && words.endsWith(mark) && (mark !== "*" || !/^\*\*[^*]/.test(words));

/** The marks are selected with the words: they come off too. */
function marksWithin({ text, from, to }: Writing, mark: string): Writing | null {
  const words = text.slice(from, to);
  if (mark.trim() !== mark || words.includes("\n") || !isMarked(words, mark)) return null;
  const bare = words.slice(mark.length, -mark.length);
  if ((mark === "*" ? bare.replace(/\*\*/g, "") : bare).includes(mark)) return null;
  return put({ text, from, to }, bare);
}

function isOpen(before: string, mark: string): boolean {
  const parts = mark === "*" ? before.replace(/\*\*/g, "").split(mark) : before.split(mark);
  return parts.length % 2 === 0;
}

function closesHere(text: string, at: number, mark: string): boolean {
  if (mark === "`") return text[at] === "`";
  const stars = /^\*+/.exec(text.slice(at))?.[0].length ?? 0;
  return mark === "**" ? stars >= 2 : stars === 1 || stars === 3;
}

/** Just before a closing mark, pressing again ends what was being marked. */
function stepOut({ text, from, to }: Writing, mark: string): Writing | null {
  if (from !== to || mark.trim() !== mark) return null;
  const line = text.slice(text.lastIndexOf("\n", from - 1) + 1, from);
  if (!isOpen(line, mark) || !closesHere(text, from, mark)) return null;
  const n = mark.length;
  if (text.slice(from - n, from) === mark) return put({ text, from: from - n, to: from + n }, "");
  return { text, from: from + n, to: from + n };
}

/** What starts a line, its words, and the spaces after them. */
const LINE = /^(\s*(?:(?:#{1,4}|[-*]|\d+\.|>)\s+)*)(.*?)(\s*)$/;
const NOT_WORDS = /^\s*(-{3,}|\*{3,}|\|.*)\s*$/;

/** A mark works inside one paragraph, so each line gets its own. */
function markLines({ text, from, to }: Writing, mark: string): Writing | null {
  const chosen = text.slice(from, to);
  if (!chosen.includes("\n") || !mark.startsWith("*")) return null;
  let at = from;
  const lines = chosen.split("\n").map((line) => {
    const [, start = "", words = "", end = ""] = LINE.exec(line) ?? [];
    const use = words !== "" && !NOT_WORDS.test(line) && !inside(text, at + 1, BLOCK);
    at += line.length + 1;
    return { line, start, words, end, use };
  });
  const all = lines.filter((l) => l.use).every((l) => isMarked(l.words, mark));
  const marked = (words: string) => {
    if (all) return words.slice(mark.length, -mark.length);
    return isMarked(words, mark) ? words : mark + words + mark;
  };
  return put({ text, from, to }, lines.map((l) => (l.use ? l.start + marked(l.words) + l.end : l.line)).join("\n"));
}

function mark(w: Writing, sign: string, word: string): Writing {
  const n = sign.length;
  if (inside(w.text, w.from, FENCE)) return putBlock(w, sign + word + sign, n, n + word.length);
  const t = trimmed(w);
  const words = t.text.slice(t.from, t.to) || word;
  return marksAround(t, sign, word) ?? marksWithin(t, sign) ?? stepOut(t, sign) ?? markLines(t, sign)
    ?? put({ text: t.text, from: t.from, to: t.to }, sign + words + sign, n, n + words.length);
}

type LineChange = (line: string, i: number, all: string[]) => string;

/** Changes every chosen line, leaving empty lines, code and tables as they are. */
function changeLines(w: Writing, change: LineChange): Writing {
  const { text, from, to } = w;
  if (inside(text, from, BLOCK)) {
    const start = change("", 0, [""]);
    return putBlock(w, start, start.length, start.length);
  }
  const start = from ? text.lastIndexOf("\n", from - 1) + 1 : 0;
  // A selection that ends at the start of a line does not mean that line.
  const last = to > from && text[to - 1] === "\n" ? to - 1 : to;
  const found = text.indexOf("\n", Math.max(last, start));
  const end = found < 0 ? text.length : found;
  const lines = text.slice(start, end).split("\n");
  if (lines.length === 1) {
    const line = change(lines[0]!, 0, lines);
    return put({ text, from: start, to: end }, line, line.length);
  }
  let at = start;
  const keep = lines.map((line) => {
    const here = at;
    at += line.length + 1;
    return !line.trim() || inside(text, here + 1, BLOCK) || /^(```|\|)/.test(line);
  });
  const used = lines.filter((_, i) => !keep[i]);
  let n = 0;
  return put({ text, from: start, to: end }, lines.map((line, i) => (keep[i] ? line : change(line, n++, used))).join("\n"));
}

const bare = (line: string) => line.replace(/^(#{1,4} |- \[[ xX]\] |- |\d+\. |> )/, "");
const each = (lines: string[], start: RegExp) => lines.some((l) => l.trim()) && lines.every((l) => start.test(l));

/** A heading, then one size smaller, then none. */
function heading(line: string): string {
  if (line.startsWith("### ")) return line.slice(4);
  return /^##? /.test(line) ? `#${line}` : `## ${bare(line)}`;
}

export type MarkdownTool = "bold" | "italic" | "heading" | "bullets" | "numbers" | "tasks" | "quote" | "table" | "diagram" | "code" | "line";

const DIAGRAM = "```mermaid\nflowchart LR\nStart --> Finish\n```";
const TABLE = "| Column 1 | Column 2 |\n| --- | --- |\n|  |  |";

export const markdownTools: Record<MarkdownTool, (w: Writing) => Writing> = {
  bold: (w) => mark(w, "**", "bold words"),
  italic: (w) => mark(w, "*", "words"),
  code: (w) => mark(w, w.text.slice(w.from, w.to).includes("\n") ? "\n```\n" : "`", "code"),
  heading: (w) => changeLines(w, heading),
  bullets: (w) => changeLines(w, (line, _, all) => {
    if (each(all, /^- (?!\[[ xX]\] )/)) return line.slice(2);
    return `- ${bare(line)}`;
  }),
  numbers: (w) => changeLines(w, (line, i, all) => (each(all, /^\d+\. /) ? line.replace(/^\d+\. /, "") : `${i + 1}. ${bare(line)}`)),
  tasks: (w) => changeLines(w, (line, _, all) => {
    if (each(all, /^- \[[ xX]\] /)) return line.slice(6);
    return /^- \[[ xX]\] /.test(line) ? line : `- [ ] ${bare(line)}`;
  }),
  quote: (w) => changeLines(w, (line, _, all) => {
    if (each(all, /^> /)) return line.slice(2);
    return line.startsWith("> ") ? line : `> ${line}`;
  }),
  table: (w) => putBlock(w, TABLE, 2, 10),
  diagram: (w) => putBlock(w, DIAGRAM, 24, DIAGRAM.length - 4),
  line: (w) => putBlock(w, "---\n", 4, 4),
};

export const addPicture = (w: Writing, { name, address }: { name: string; address: string }): Writing =>
  putBlock(w, `![${plain(name)}](${safe(address)})`, 2, 2 + plain(name).length);

/** Words inside square brackets cannot hold brackets of their own. */
const plain = (words: string) => words.replace(/[[\]\\\n]/g, "");
const safe = (address: string) => address.replace(/[<>\s]/g, encodeURIComponent).replace(/\(/g, "%28").replace(/\)/g, "%29");

/** The words a new link starts with: what is selected, unless that is a link or code already. */
export const wordsToLink = ({ text, from, to }: Writing) => (inside(text, from, SOLID) ? "" : text.slice(from, to).replace(/\n/g, " ").slice(0, 300));

/** Where a link goes: over what is selected, or after what it would break. */
function linkPlace({ text, from, to }: Writing) {
  const closing = from === to && /^(\*{1,3}(?!\*)(?=\W|$)|`)/.test(text.slice(from));
  const end = past(text, from, closing ? WHOLE : SOLID);
  if (end !== from) return { from: end, to: end, moved: true, code: false };
  const code = to > from && text[from - 1] === "`" && text[to] === "`";
  return code ? { from: from - 1, to: to + 1, moved: false, code } : { from, to, moved: false, code };
}

function spaceBefore(before: string, empty: boolean, moved: boolean): string {
  if (before.endsWith("```")) return "\n\n";
  return moved || (empty && /[\w)\]`.,!?:;]$/.test(before)) ? " " : "";
}

export function addLink(w: Writing, link: { words: string; address: string }): Writing {
  const { from, to, moved, code } = linkPlace(w);
  const empty = from === to;
  const words = code ? `\`${plain(link.words)}\`` : plain(link.words);
  const written = `${spaceBefore(w.text.slice(0, from), empty, moved)}[${words}](${safe(link.address)})`;
  const after = empty && /^\w/.test(w.text.slice(to)) ? " " : "";
  return put({ text: w.text, from, to }, written + after, written.length, written.length);
}

const lineEnd = (text: string, at: number) => {
  const end = text.indexOf("\n", at);
  return end < 0 ? text.length : end;
};

/** A new row below the one the cursor is in, never between the titles and the line under them. */
function nextRow(text: string, from: number, start: number): Writing {
  let end = lineEnd(text, from);
  const under = text.slice(end + 1, lineEnd(text, end + 1));
  if (/^\|[\s:|-]+$/.test(under) && under.includes("-")) end += 1 + under.length;
  const columns = Math.max(1, text.slice(start, lineEnd(text, start)).split("|").length - 2);
  return put({ text, from: end, to: end }, `\n${"|  ".repeat(columns)}|`, 3, 3);
}

const ITEM = /^(\s*)([-*]|(\d+)\.)\s(\[[ xX]\]\s)?(.*)/;

/** The next item of the list the cursor is in. An item left empty ends the list. */
function nextItem(text: string, from: number, start: number): Writing | null {
  const item = ITEM.exec(text.slice(start, from));
  if (!item) return null;
  const [, space, sign, number, task, words] = item;
  if (!words?.trim()) return put({ text, from: start, to: from }, "");
  const next = `\n${space}${number ? `${Number(number) + 1}.` : sign} ${task ? "[ ] " : ""}`;
  return put({ text, from, to: from }, next, next.length);
}

/** What Enter does in a list, a table or a picture. Null is an ordinary new line. */
export function pressEnter({ text, from, to }: Writing): Writing | null {
  const start = from ? text.lastIndexOf("\n", from - 1) + 1 : 0;
  if (text[start] === "|" && from > start && inside(text, from, BLOCK)) return nextRow(text, from, start);
  if (inside(text, from, PICTURE)) {
    const end = past(text, to, SOLID);
    return text[end] === "\n" ? { text, from: end + 1, to: end + 1 } : put({ text, from: end, to: end }, "\n", 1);
  }
  return from !== to || inside(text, from, FENCE) ? null : nextItem(text, from, start);
}

interface Item {
  /** Where its line starts in the text. */
  at: number;
  indent: number;
  sign: string;
}

const itemOf = (line: string, at: number): Item | null => {
  const item = /^([ \t]*)([-*+]|\d+[.)])[ \t]/.exec(line);
  return item && { at, indent: item[1]!.length, sign: item[2]! };
};

/** The items of the list before a line, the nearest first. The list ends at a line that is no part of one. */
function itemsBefore(text: string, start: number): Item[] {
  const items: Item[] = [];
  for (let end = start - 1; end >= 0;) {
    const at = end ? text.lastIndexOf("\n", end - 1) + 1 : 0;
    const line = text.slice(at, end);
    const item = itemOf(line, at);
    if (item) items.push(item);
    else if (/^\S/.test(line)) break;
    end = at - 1;
  }
  return items;
}

/** How far a line moves: under the item above it, or out to the item it is under. Null where it cannot. */
function moveOf(item: Item, before: Item[], back: boolean): number | null {
  if (back) return item.indent === 0 ? null : (before.find((b) => b.indent < item.indent)?.indent ?? 0) - item.indent;
  const above = before.find((b) => b.indent <= item.indent);
  return above?.indent === item.indent ? above.sign.length + 1 : null;
}

/** The number an item has where it is moved to. */
function numberAt(before: Item[], indent: number): number {
  const above = before.find((b) => b.indent <= indent);
  return above?.indent === indent ? (parseInt(above.sign, 10) || 0) + 1 : 1;
}

const spaces = (line: string) => /^\s*/.exec(line)![0].length;
const moved = (line: string, by: number) => {
  if (by < 0) return line.slice(Math.min(-by, spaces(line)));
  return line.trim() ? " ".repeat(by) + line : line;
};

/** The end of the item at a place, with what is under it. */
function endOf(text: string, at: number, indent: number): number {
  let end = lineEnd(text, at);
  while (end < text.length) {
    const next = text.slice(end + 1, lineEnd(text, end + 1));
    if (next.trim() === "" || spaces(next) <= indent) break;
    end = lineEnd(text, end + 1);
  }
  return end;
}

/** What Tab does in a list: the item, and what is under it, goes one step in, or back out with Shift. Null leaves the box. */
export function pressTab({ text, from, to }: Writing, back: boolean): Writing | null {
  const start = from ? text.lastIndexOf("\n", from - 1) + 1 : 0;
  const item = itemOf(text.slice(start, lineEnd(text, start)), start);
  if (!item || inside(text, from, FENCE)) return null;
  const before = itemsBefore(text, start);
  const by = moveOf(item, before, back);
  if (by === null) return null;
  const end = endOf(text, Math.max(from, to > from && text[to - 1] === "\n" ? to - 1 : to), item.indent);
  const lines = text.slice(start, end).split("\n").map((line) => moved(line, by));
  const numbered = lines[0]!.replace(/^(\s*)\d+(?=[.)])/, (_, space: string) => space + numberAt(before, item.indent + by));
  const first = numbered.length - (lineEnd(text, start) - start);
  lines[0] = numbered;
  const all = lines.join("\n");
  const grown = all.length - (end - start);
  const at = Math.max(start, from + first);
  return { text: text.slice(0, start) + all + text.slice(end), from: at, to: from === to ? at : Math.max(at, to + grown) };
}

/** Whether what was typed is the address of a web page or of a mailbox. */
export const isAddress = (typed: string) =>
  /^(https?:\/\/|mailto:|www\.)\S+$|^[\w-]+(\.[\w-]+)*\.[a-z]{2,}\/\S*$/i.test(typed.trim());

export const wholeAddress = (typed: string) => (/^(https?:\/\/|mailto:)/i.test(typed.trim()) ? typed.trim() : `https://${typed.trim()}`);

export function countWords(text: string): number {
  return text.replace(/```[\s\S]*?```/g, " ").match(/[\p{L}\p{N}][^\s|]*/gu)?.length ?? 0;
}

/** How many characters a reader would count: one for an emoji, though it is stored as two. */
export const countCharacters = (text: string) => text.length - (text.match(/[\uD800-\uDBFF][\uDC00-\uDFFF]/g)?.length ?? 0);
