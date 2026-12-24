import { describe, expect, it } from "vitest";

import { changePlaces, compareLines, compareWords, countChanges, foldSame, shortenSame, sideBySide, type CompareLine } from "./compare";

const side = (lines: CompareLine[], leave: "added" | "removed") => lines.filter((l) => l.mark !== leave).map((l) => l.text).join("\n");
const say = (lines: CompareLine[]) => lines.map((l) => `${{ same: " ", added: "+", removed: "-" }[l.mark]}${l.text}`);

describe("compareLines", () => {
  it("keeps what is the same and says what came and went", () => {
    expect(say(compareLines("a\nb\nc", "a\nx\nc\nd"))).toEqual([" a", "-b", "+x", " c", "+d"]);
  });

  it("numbers each line in the text it is from", () => {
    expect(compareLines("a\nb\nc", "b\nc\nd").map((l) => [l.before, l.after])).toEqual([[1, undefined], [2, 1], [3, 2], [undefined, 3]]);
  });

  it.each([
    ["nothing and something", "", "a\nb"],
    ["a moved block", "one\ntwo\nthree\nfour", "three\nfour\none\ntwo"],
    ["repeated lines", "a\n\nb\n\nc\n", "a\n\n\nb\nc\n\n"],
  ])("gives both texts back: %s", (_, a, b) => {
    const lines = compareLines(a, b);
    expect(side(lines, "added")).toBe(a);
    expect(side(lines, "removed")).toBe(b);
  });

  it("compares two long texts quickly, and finds the small change in them", () => {
    const row = (i: number) => (i % 2 ? `row ${i}` : "the same everywhere");
    const a = Array.from({ length: 20_000 }, (_, i) => row(i));
    const b = a.flatMap((t, i) => (i % 1000 === 501 ? [`changed ${i}`, "new"] : [t]));
    const started = performance.now();
    const lines = compareLines(a.join("\n"), b.join("\n"));
    expect(performance.now() - started).toBeLessThan(2000);
    expect(countChanges(lines)).toEqual({ added: 40, removed: 20 });
    expect(side(lines, "removed")).toBe(b.join("\n"));
  });

  it("does not compare every pair of two long texts that share nothing", () => {
    const many = (word: string) => Array.from({ length: 20_000 }, (_, i) => `${word} ${i}`).join("\n");
    expect(countChanges(compareLines(many("a"), many("b")))).toEqual({ added: 20_000, removed: 20_000 });
  });

  it("marks the words of a line that was changed, not of one that was replaced", () => {
    const [before, after] = compareLines("  sum(r.total) as sales,", "  sum(r.total - r.returned) as sales,");
    expect(before!.words?.every((w) => w.mark === "same")).toBe(true);
    expect(after!.words?.find((w) => w.mark === "added")?.text).toBe(" - r.returned");
    expect(compareLines("limit 50", "having x > 2")[0]!.words).toBeUndefined();
  });
});

it("compares words, and keeps letters of every alphabet together", () => {
  expect(compareWords("sales at the café", "sales at the cafés")).toEqual([
    { mark: "same", text: "sales at the " },
    { mark: "removed", text: "café" },
    { mark: "added", text: "cafés" },
  ]);
});

describe("showing only what changed", () => {
  const texts = (n: number, changed: number[]) => {
    const a = Array.from({ length: n }, (_, i) => `line ${i}`);
    return compareLines(a.join("\n"), a.map((t, i) => (changed.includes(i) ? `other ${i} words` : t)).join("\n"));
  };

  it("folds what is far from a change, with three lines around it", () => {
    expect(foldSame(texts(30, [10])).map((r) => [r.folded, r.to - r.from])).toEqual([[true, 7], [false, 8], [true, 16]]);
  });

  it("does not fold fewer than four lines", () => {
    // Three lines stay the same between the two that are shown around each.
    expect(foldSame(texts(17, [3, 13])).map((r) => r.folded)).toEqual([false]);
    expect(foldSame(texts(18, [3, 14])).map((r) => r.folded)).toEqual([false, true, false]);
  });

  it("counts neighboring lines as one place", () => {
    expect(changePlaces(compareLines("a\nb\nc\nd", "a\nx\ny\nd\ne"))).toEqual([1, 6]);
  });

  it("puts what was removed beside what was added", () => {
    const lines = compareLines("a\nb\nc", "a\nx\ny\nz\nc");
    expect(sideBySide(lines, 0, lines.length)).toEqual([[0, 0], [1, 2], [null, 3], [null, 4], [5, 5]]);
  });

  it("cuts long passages that stay the same between whole words", () => {
    const long = "word ".repeat(100);
    const { words, shortened } = shortenSame([{ mark: "same", text: long }, { mark: "added", text: long }]);
    expect(shortened).toBe(true);
    expect(words[0]!.text).toMatch(/^(word )+\[…\]( word)+ $/);
    expect(words[1]!.text).toBe(long);
  });
});
