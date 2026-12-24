import { describe, expect, it } from "vitest";

import { hasOwnBox, nameInTitle, sayDoing, typedRight, wordToType } from "./question";

describe("the words of a question", () => {
  it("names the thing in the title, or its kind when the name would fill it", () => {
    expect(nameInTitle("Store reports", "collection")).toBe("“Store reports”");
    expect(nameInTitle("a".repeat(90), "collection")).toBe(`“${"a".repeat(90)}”`);
    expect(nameInTitle("a".repeat(91), "collection")).toBe("this collection");
    expect(hasOwnBox(undefined)).toBe(false);
  });

  it("counts characters as they are read", () => {
    expect(hasOwnBox("🙂".repeat(90))).toBe(false);
  });

  it("asks for the name, and for one word when the name is long", () => {
    expect(wordToType("a".repeat(40))).toBe("a".repeat(40));
    expect(wordToType("a".repeat(41))).toBe("delete");
  });

  it.each([
    ["store reports ", "Store reports", true],
    ["Store report", "Store reports", false],
    ["", "Store reports", false],
    ["DELETE", "a".repeat(41), true],
  ])("reads %j for %j as %s", (typed, name, right) => {
    expect(typedRight(typed, name)).toBe(right);
  });

  it("says what the button is doing", () => {
    expect(sayDoing("Delete collection")).toBe("Deleting…");
    expect(sayDoing("Resync partitions")).toBe("Working…");
  });
});
