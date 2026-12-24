import type { Mistake } from "./documentMistakes";

// Python and CSS: brackets, quotes and, in Python, a block line with no colon.
// Nothing else is certain without the language itself.

const CLOSES: Record<string, string> = { "(": ")", "[": "]", "{": "}" };
const OPENS: Record<string, string> = { ")": "(", "]": "[", "}": "{" };

export const neverClosed = (line: number, bracket: string): Mistake => ({ line, why: `The ${bracket} on this line is never closed.` });

type Kind = "long" | "quote" | "remark" | "joined" | "newline" | "open" | "close" | "colon" | "word" | "other";

// The parts of each language that matter here, in the order they are tried.
const PARTS = {
  python: /(?<long>"""|''')|(?<quote>["'])|(?<remark>#[^\n]*)|(?<joined>\\\n)|(?<newline>\n)|(?<open>[([{])|(?<close>[)\]}])|(?<colon>:)|(?<word>[\p{L}_][\p{L}\p{N}_]*)|(?<other>[^\s])/guy,
  css: /(?<remark>\/\*|url\((?=[^"'\s])[^)]*\))|(?<quote>["'])|(?<newline>\n)|(?<open>[([{])|(?<close>[)\]}])|(?<other>[^\s])/giuy,
};

const TEXT_END: Record<string, RegExp> = {
  '"': /(?:\\[\s\S]|[^"\\\n])*"/y,
  "'": /(?:\\[\s\S]|[^'\\\n])*'/y,
  '"""': /(?:\\[\s\S]|(?!""")[^\\])*"""/y,
  "'''": /(?:\\[\s\S]|(?!''')[^\\])*'''/y,
};

const BLOCK = /(?:async\s+(?:def|for|with)|def|class|if|elif|else|for|while|try|except|finally|with)\b(?!\s*[=.,)])/y;

class Scan {
  private at = 0;
  private line = 1;
  private readonly open: { bracket: string; line: number }[] = [];
  /** The statement being read, in Python. */
  private head = "";
  private headLine = 1;
  private fresh = true;
  private colon = false;
  private lambdas = 0;

  constructor(private readonly text: string, private readonly language: keyof typeof PARTS) {}

  run(): Mistake | null {
    const parts = PARTS[this.language];
    while (this.at < this.text.length) {
      parts.lastIndex = this.at;
      const m = parts.exec(this.text);
      if (!m) {
        this.at++;
        continue;
      }
      const kind = Object.keys(m.groups!).find((k) => m.groups![k] !== undefined) as Kind;
      const start = this.at;
      this.at += m[0].length;
      const wrong = this.part(kind, m[0], start);
      if (wrong) return wrong;
    }
    const last = this.open[this.open.length - 1];
    return last ? neverClosed(last.line, last.bracket) : this.endStatement();
  }

  private part(kind: Kind, text: string, start: number): Mistake | null {
    if (kind === "newline" || kind === "joined") {
      this.line++;
      return kind === "newline" && this.open.length === 0 ? this.endStatement() : null;
    }
    if (kind === "remark") return text === "/*" ? this.comment() : null;
    return this.code(kind, text, start);
  }

  private code(kind: Kind, text: string, start: number): Mistake | null {
    if (this.fresh) this.startStatement(start);
    if (kind === "long" || kind === "quote") return this.quoted(text);
    if (kind === "close") return this.close(text);
    if (kind === "open") this.open.push({ bracket: text, line: this.line });
    else if (this.open.length === 0) this.inStatement(text);
    return null;
  }

  private startStatement(start: number) {
    this.fresh = false;
    this.headLine = this.line;
    BLOCK.lastIndex = start;
    this.head = this.language === "python" ? (BLOCK.exec(this.text)?.[0] ?? "") : "";
  }

  private inStatement(text: string) {
    if (text === "lambda") this.lambdas++;
    if (text !== ":") return;
    if (this.lambdas > 0) this.lambdas--;
    else this.colon = true;
  }

  private endStatement(): Mistake | null {
    const { head, headLine, colon } = this;
    this.head = "";
    this.colon = false;
    this.lambdas = 0;
    this.fresh = true;
    return head && !colon ? { line: headLine, why: `A colon is missing at the end of this “${head}” line.` } : null;
  }

  private skipTo(end: number) {
    this.line += this.text.slice(this.at, end).split("\n").length - 1;
    this.at = end;
  }

  private comment(): Mistake | null {
    const end = this.text.indexOf("*/", this.at);
    if (end < 0) return { line: this.line, why: "The comment that starts here is never closed." };
    this.skipTo(end + 2);
    return null;
  }

  private quoted(quote: string): Mistake | null {
    const end = TEXT_END[quote]!;
    end.lastIndex = this.at;
    if (end.test(this.text)) {
      this.skipTo(end.lastIndex);
      return null;
    }
    return { line: this.line, why: quote.length === 3 ? "The text that starts here in triple quotes is never closed." : "The text that starts here has no closing quote." };
  }

  private close(bracket: string): Mistake | null {
    const last = this.open.pop();
    if (!last) return { line: this.line, why: `This ${bracket} has no ${OPENS[bracket]} before it.` };
    return CLOSES[last.bracket] === bracket ? null : neverClosed(last.line, last.bracket);
  }
}

export function bracketMistake(text: string, language: keyof typeof PARTS): Mistake | null {
  return new Scan(text, language).run();
}
