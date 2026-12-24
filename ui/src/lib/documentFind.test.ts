import { describe, expect, it } from "vitest";

import { findInLines, paint, placesIn } from "./documentFind";

describe("finding words", () => {
  it("finds every place, whatever the capitals", () => {
    expect(findInLines(["Store one, store two", "none", "a STORE"], "store")).toEqual([
      { line: 0, from: 0, to: 5 },
      { line: 0, from: 11, to: 16 },
      { line: 2, from: 2, to: 7 },
    ]);
  });

  it("reads signs as they are written", () => {
    expect(placesIn("sum(a.b) + sum(aXb)", "(a.b)")).toEqual([{ from: 3, to: 8 }]);
  });

  it("finds the right letters where a capital is longer than the letter", () => {
    const text = "İİ store";
    const [place] = placesIn(text, "store");
    expect(text.slice(place!.from, place!.to)).toBe("store");
  });

  it("finds nothing for no words", () => {
    expect(findInLines(["a"], "")).toEqual([]);
  });
});

describe("painting a line", () => {
  const kinds = (line: string) => paint(line).map((p) => [p.kind, p.text]);

  it("tells texts and remarks from the rest", () => {
    expect(kinds(`x = "a # b" # why`)).toEqual([["plain", "x = "], ["string", `"a # b"`], ["plain", " "], ["remark", "# why"]]);
    expect(kinds("-- all of it")).toEqual([["remark", "-- all of it"]]);
  });

  it("leaves an address and a color alone", () => {
    expect(kinds("see https://example.com/a#b")).toEqual([["plain", "see https://example.com/a#b"]]);
  });
});
