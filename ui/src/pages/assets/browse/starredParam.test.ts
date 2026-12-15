import { describe, expect, it } from "vitest";
import { readStarred, withStarred } from "./starredParam";

describe("the Starred filter in the address (#3073)", () => {
  it("reads ?starred=1 and nothing else as on", () => {
    expect(readStarred("?starred=1")).toBe(true);
    expect(readStarred("?project=p1&starred=1")).toBe(true);
    expect(readStarred("?starred=true")).toBe(false);
    expect(readStarred("")).toBe(false);
  });

  it("sets and removes the parameter, keeping every other one", () => {
    expect(withStarred("", true)).toBe("?starred=1");
    expect(withStarred("?project=p1", true)).toBe("?project=p1&starred=1");
    expect(withStarred("?project=p1&starred=1", false)).toBe("?project=p1");
    expect(withStarred("?starred=1", false)).toBe("");
  });
});
