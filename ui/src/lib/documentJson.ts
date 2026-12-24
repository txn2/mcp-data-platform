import type { Mistake } from "./documentMistakes";

const CUT_OFF = "The file stops here before it is complete. A bracket or quote is still open.";
const NO_END_QUOTE = "The text that starts here has no closing quote.";
const LEFT_OVER_COMMA = "There is a comma before this with nothing after it.";
const ESCAPE = /\\(?:["\\/bfnrt]|u[0-9a-f]{4})/iy;
const PLAIN_TEXT = /[^"\\\n\t]+/y;
const WORD = /[^\s,}\]:]+/y;
const VALUE = /^(?:true|false|null|-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?)$/;

class Wrong extends Error {
  constructor(readonly at: number, readonly why: string) {
    super(why);
  }
}

/** Reads JSON as the standard has it, and stops at the first thing that is not. */
class Reader {
  private at = 0;

  constructor(private readonly text: string) {}

  read() {
    this.value();
    this.space();
    if (this.at < this.text.length) throw new Wrong(this.at, "There is something after the end of the file.");
  }

  line(at: number) {
    return this.text.slice(0, at).split("\n").length;
  }

  /** A method, not a getter: reading moves on between two calls. */
  private next(): string | undefined {
    return this.text[this.at];
  }

  private space() {
    while (/\s/.test(this.next() ?? "")) this.at++;
  }

  private take(pattern: RegExp): string {
    pattern.lastIndex = this.at;
    const found = pattern.exec(this.text)?.[0] ?? "";
    this.at += found.length;
    return found;
  }

  /** The last sign before here that is not a space. */
  private get before() {
    let k = this.at - 1;
    while (k > 0 && /\s/.test(this.text[k]!)) k--;
    return k;
  }

  private string(single: string) {
    if (this.next() === "'") throw new Wrong(this.at, single);
    const start = this.at++;
    for (;;) {
      this.take(PLAIN_TEXT);
      if (this.next() === '"') break;
      if (this.next() === undefined || this.next() === "\n") throw new Wrong(start, NO_END_QUOTE);
      if (this.next() === "\t") throw new Wrong(this.at, "A tab inside text must be written as \\t.");
      if (!this.take(ESCAPE)) throw new Wrong(this.at, `\\${this.text[this.at + 1] ?? ""} is not allowed inside text. To write a backslash, use two.`);
    }
    this.at++;
  }

  private value() {
    this.space();
    const c = this.next();
    if (c === undefined) throw new Wrong(this.before, CUT_OFF);
    if (c === '"' || c === "'") this.string('Text needs double quotes ("), not single ones.');
    else if (c === "{" || c === "[") this.group(c === "{" ? "}" : "]");
    else this.word();
  }

  private word() {
    const start = this.at;
    const word = this.take(WORD);
    if (!word) throw new Wrong(start, "A value is missing here.");
    if (!VALUE.test(word)) throw new Wrong(start, `“${word.slice(0, 30)}” is not a value. Use true, false, null, a number, or text in double quotes.`);
  }

  private name(end: string) {
    if (this.next() === undefined) throw new Wrong(this.before, CUT_OFF);
    if (this.next() !== '"' && this.next() !== "'") throw new Wrong(this.at, this.next() === end ? LEFT_OVER_COMMA : "A name in double quotes is expected here.");
    this.string('Names need double quotes ("), not single ones.');
    this.space();
    if (this.next() !== ":") throw new Wrong(this.before, "A colon is missing after this name.");
    this.at++;
  }

  private group(end: string) {
    this.at++;
    this.space();
    if (this.next() === end) {
      this.at++;
      return;
    }
    do {
      this.space();
      if (end === "}") this.name(end);
      else if (this.next() === end) throw new Wrong(this.at, LEFT_OVER_COMMA);
      this.value();
      this.space();
    } while (this.goesOn(end));
  }

  /** After a value: a comma goes on, the bracket ends it, the rest is wrong. */
  private goesOn(end: string): boolean {
    const c = this.next();
    if (c === "," || c === end) {
      this.at++;
      return c === ",";
    }
    if (c === undefined) throw new Wrong(this.before, CUT_OFF);
    if (c === "}" || c === "]") throw new Wrong(this.at, `This closes with ${c}, but ${end} is needed.`);
    const before = this.before;
    const sameLine = this.line(before) === this.line(this.at);
    const word = this.take(WORD).slice(0, 20) || c;
    throw new Wrong(before, sameLine ? `A comma is missing before “${word}”.` : "A comma is missing at the end of this line.");
  }
}

export function jsonMistake(text: string): Mistake | null {
  const reader = new Reader(text);
  try {
    reader.read();
    return null;
  } catch (e) {
    if (e instanceof Wrong) return { line: reader.line(e.at), why: e.why };
    // Nested deeper than the browser can follow: nothing certain can be said.
    if (e instanceof RangeError) return null;
    throw e;
  }
}
