import { neverClosed } from "./documentBrackets";
import type { Mistake } from "./documentMistakes";

// YAML: a line that stands where a name must be, an indent made of tabs, or a
// bracket or quote that is never closed. The rest depends on what reads it.

const NO_END_QUOTE = "The text that starts here has no closing quote.";
const NAMED = /^("(?:[^"\\]|\\.)*"|'[^']*'|[^\s#"'[{][^#]*?):(?:\s+(.*))?$/;
const STARTS_A_NAME = /^\s*[\w-]+:(?:\s|$)/;

const closesText = (line: string, quote: string) => (quote === '"' ? line.replace(/\\./g, "") : line.replace(/''/g, "")).includes(quote);

/** How many more brackets a line opens than it closes, outside texts and remarks. */
function depthOf(line: string): number {
  const bare = line.replace(/"(?:[^"\\]|\\.)*"|'(?:[^']|'')*'/g, "").replace(/(^|\s)#.*$/, "");
  return (bare.match(/[[{]/g) ?? []).length - (bare.match(/[\]}]/g) ?? []).length;
}

/** Something that goes on over several lines, from the line it began on. */
interface Unfinished {
  sign: string;
  line: number;
  indent: number;
  /** Brackets still open. */
  depth: number;
}

const unclosed = (o: Unfinished): Mistake => (o.depth > 0 ? neverClosed(o.line, o.sign) : { line: o.line, why: NO_END_QUOTE });

class Scan {
  /** The indents at which names stand, outermost first. */
  private names: number[] = [];
  /** The indent of a block of text that is being passed over. */
  private block: number | null = null;
  private unfinished: Unfinished | null = null;

  run(text: string): Mistake | null {
    for (const [i, line] of text.split("\n").entries()) {
      const wrong = line.trim() ? this.line(line, i + 1) : null;
      if (wrong) return wrong;
    }
    return this.unfinished && unclosed(this.unfinished);
  }

  private line(text: string, no: number): Mistake | null {
    const indent = /^ */.exec(text)![0].length;
    if (this.block !== null && indent > this.block) return null;
    this.block = null;
    if (this.unfinished) return this.goOn(this.unfinished, text, indent);
    if (this.isAside(text)) return null;
    if (/^ *\t/.test(text)) return { line: no, why: "This line is indented with a tab. Use spaces." };
    return this.entry(text, no, indent);
  }

  /** A remark, or a line that divides documents. */
  private isAside(text: string): boolean {
    if (/^(?:---|\.\.\.)(?:\s|$)/.test(text)) {
      this.names = [];
      return true;
    }
    return /^\s*#/.test(text) || (text.startsWith("%") && this.names.length === 0);
  }

  private goOn(open: Unfinished, text: string, indent: number): Mistake | null {
    const byQuote = open.depth === 0;
    if (byQuote && closesText(text, open.sign)) this.unfinished = null;
    else if (indent <= open.indent && STARTS_A_NAME.test(text)) return unclosed(open);
    else if (!byQuote) {
      open.depth += depthOf(text);
      if (open.depth <= 0) this.unfinished = null;
    }
    return null;
  }

  private entry(text: string, no: number, indent: number): Mistake | null {
    const [, dashes = "", rest = ""] = /^((?: *- +)*)(.*)$/.exec(text)!;
    const at = Math.max(indent, dashes.length);
    const isItem = /^ *-(?:\s|$)/.test(text);
    this.names = this.names.filter((n) => n <= (isItem ? indent : at));
    const named = NAMED.exec(rest.trimStart());
    const among = this.names.includes(at);
    if (named) {
      if (!among) this.names.push(at);
      this.value(named[2] ?? "", no, at, at);
      return null;
    }
    if (among && !isItem && !rest.startsWith("?")) return { line: no, why: "A colon is missing between the name and the value." };
    this.value(rest.trimStart(), no, at, indent);
    return null;
  }

  private value(raw: string, no: number, at: number, blockIndent: number) {
    const value = raw.replace(/^[&!]\S+\s*/, "");
    const first = value[0] ?? "";
    if (/^[|>][+-]?\d?[+-]?\s*(?:#.*)?$/.test(value)) this.block = blockIndent;
    else if ((first === '"' || first === "'") && !closesText(value.slice(1), first)) this.unfinished = { sign: first, line: no, indent: at, depth: 0 };
    else if ((first === "[" || first === "{") && depthOf(value) > 0) this.unfinished = { sign: first, line: no, indent: at, depth: depthOf(value) };
  }
}

export const yamlMistake = (text: string): Mistake | null => new Scan().run(text);
