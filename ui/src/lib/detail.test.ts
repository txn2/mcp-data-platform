import { describe, expect, it } from "vitest";

import { ChangedMeanwhile, isBlankValue, sameValue, saySaveFailed } from "./detail";

describe("a fact", () => {
  it("is blank when nothing is in it, and not when it is 0 or false", () => {
    expect([null, undefined, "", "  ", []].every(isBlankValue)).toBe(true);
    expect([0, false, "a", ["a"]].some(isBlankValue)).toBe(false);
  });

  it("is the same when it says the same", () => {
    expect(sameValue(["a", "b"], ["a", "b"])).toBe(true);
    expect(sameValue("a", "b")).toBe(false);
  });

  it("says why a save failed, and that nothing typed is lost", () => {
    expect(saySaveFailed(new Error("the name is taken."))).toBe("It was not saved: the name is taken. What you entered is still here.");
    expect(saySaveFailed("x")).toContain("the connection dropped");
    expect(new ChangedMeanwhile("new", "Jordan Lee").theirs).toBe("new");
  });
});
