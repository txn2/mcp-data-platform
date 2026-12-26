import { describe as about, expect, it } from "vitest";

import { askFor, describe, keyOf, notYetValues, putBack, swapValue, valuesIn, wordsInBraces } from "./values";

about("the values of a text", () => {
  it("finds {{name}} once each, in the order of the text", () => {
    expect(valuesIn("{{b}} and {{a}} and {{b}}")).toEqual(["b", "a"]);
  });

  it("leaves words in single braces as text", () => {
    expect(valuesIn('{"city": {city}}')).toEqual([]);
    expect(wordsInBraces("Answer {city} for {{store}} and {store}")).toEqual(["city"]);
  });

  it("knows a value of an earlier release whose name is not allowed today", () => {
    expect(valuesIn("Read {{my-table}}")).toEqual([]);
    expect(valuesIn("Read {{my-table}}", ["my-table"])).toEqual(["my-table"]);
  });

  it("names what is no value yet, and what it could be called", () => {
    expect(notYetValues("Compare with {{ last year }} and {{store}} and {{  }}")).toEqual([" last year "]);
    expect(keyOf(" Last year ")).toBe("last_year");
    expect(keyOf("Größe")).toBe("groe");
    expect(keyOf("2nd week")).toBe("_2nd_week");
  });

  it("renames, takes out and asks for", () => {
    expect(swapValue("{{a}} {{ab}} {{a}}", "a", "c")).toBe("{{c}} {{ab}} {{c}}");
    expect(swapValue("x {{a}} y", "a", "")).toBe("x  y");
    expect(askFor("{city} {{city}} {town}", "city")).toBe("{{city}} {{city}} {town}");
  });

  it("saves only the values of the text, with what was written about each", () => {
    expect(describe("{{a}} {{b}}", { a: { description: " Which ", required: false }, gone: { description: "x", required: true } })).toEqual([
      { name: "a", description: "Which", required: false },
      { name: "b", description: "", required: true },
    ]);
  });

  it.each([
    ["untouched", "A {{x}} B {{x}} C", "A  B  C", "A {{x}} B {{x}} C"],
    ["typed at the end", "A {{x}} B", "A  B and more", "A {{x}} B and more"],
    ["typed at the start", "A {{x}} B", "Now A  B", "Now A {{x}} B"],
    ["typed in the middle", "A {{x}} B {{x}} C", "A  BB  C", "A {{x}} BB {{x}} C"],
    ["everything replaced", "A {{x}} B", "Z", "Z{{x}}"],
  ])("puts a value back: %s", (_, before, now, want) => {
    expect(putBack(before, "x", now)).toBe(want);
  });
});
