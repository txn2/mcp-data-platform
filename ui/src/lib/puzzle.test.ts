import { createHash } from "node:crypto";
import { describe, expect, it } from "vitest";

import { hashOf, solve, zerosOf } from "./puzzle";

const hex = (words: number[]) => words.map((w) => (w >>> 0).toString(16).padStart(8, "0")).join("");

describe("the puzzle of a bot check", () => {
  it("hashes as SHA-256 does, at every length around a block", () => {
    for (const n of [0, 1, 3, 55, 56, 63, 64, 65, 119, 120, 200]) {
      const text = "a1~".repeat(70).slice(0, n);
      expect(hex(hashOf(text))).toBe(createHash("sha256").update(text).digest("hex"));
    }
  });

  it("counts the zeros at the start", () => {
    expect(zerosOf([1, 0])).toBe(31);
    expect(zerosOf([0, -1])).toBe(32);
    expect(zerosOf([0, 0])).toBe(64);
  });

  it("is solved, and can be stopped", async () => {
    expect(await solve({ token: "t", difficulty: 8 }, new AbortController().signal)).toBe(true);
    const stop = new AbortController();
    const never = solve({ token: "t", difficulty: 200 }, stop.signal);
    stop.abort();
    expect(await never).toBe(false);
  });
});
