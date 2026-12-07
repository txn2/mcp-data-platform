import { readFileSync, readdirSync } from "node:fs";
import { join, resolve } from "node:path";
import { describe, expect, it } from "vitest";

// A TableCell does not wrap, and a max-w-* class on it neither wraps nor cuts
// its text: a long sentence prints over the cells beside it (#1796, #2923). A
// cell that caps its width says what its text does at the cap.

const SRC = resolve(__dirname, "../..");
// Classes that wrap or cut, and the component that cuts its own text.
const HANDLED = /\b(truncate|whitespace-normal|line-clamp-\d|whitespace-pre-wrap|PrincipalLabel)\b/;

/** The opening tag at the start of text, whatever its attributes hold. */
function openingTag(text: string): string {
  let depth = 0;
  for (let i = 0; i < text.length; i++) {
    if (text[i] === "{") depth++;
    else if (text[i] === "}") depth--;
    else if (text[i] === ">" && depth === 0) return text.slice(0, i + 1);
  }
  return text;
}

/** The lines of capped cells whose text neither wraps nor is cut. */
function uncutCells(source: string): number[] {
  return [...source.matchAll(/<TableCell\b/g)]
    .map((m) => ({ at: m.index, tag: openingTag(source.slice(m.index)) }))
    .filter(({ tag }) => /\bmax-w-(?!none\b|full\b)/.test(tag))
    .filter(({ at, tag }) => {
      const end = tag.endsWith("/>") ? at + tag.length : source.indexOf("</TableCell>", at);
      return !HANDLED.test(source.slice(at, end));
    })
    .map(({ at }) => source.slice(0, at).split("\n").length);
}

describe("a TableCell that caps its width", () => {
  it("is told from one whose text is handled", () => {
    expect(uncutCells('<TableCell className="max-w-xs">{p.text}</TableCell>')).toEqual([1]);
    expect(uncutCells('\n<TableCell className={cn("max-w-72", a > b && "x")}>{p.text}</TableCell>')).toEqual([2]);
    expect(uncutCells('<TableCell className="max-w-xs truncate">{p.text}</TableCell>')).toEqual([]);
    expect(uncutCells('<TableCell className="max-w-xs"><div className="truncate">{p.text}</div></TableCell>')).toEqual([]);
    expect(uncutCells('<TableCell className="text-xs"><div className="max-w-xs">{p.text}</div></TableCell>')).toEqual([]);
  });

  it("wraps or cuts its text everywhere in the portal", () => {
    const found = readdirSync(SRC, { recursive: true, encoding: "utf8" })
      .filter((f) => f.endsWith(".tsx"))
      .flatMap((f) => uncutCells(readFileSync(join(SRC, f), "utf8")).map((line) => `${f}:${line}`));
    expect(found, "add truncate, whitespace-normal or line-clamp-*").toEqual([]);
  });
});
