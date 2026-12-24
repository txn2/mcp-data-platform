import { describe, expect, it } from "vitest";

import { byteTicks, compare, formatCount, formatShare, formatTook, labelled, level, linePath, lonePoints, ticks, weekCells } from "./chart";

describe("numbers in a chart", () => {
  it.each([[0, "0"], [5020, "5,020"], [0.256, "0.26"], [12.4, "12"], [1_240_000, "1.2 million"], [999_960_000, "1 billion"]])("writes %d as %s", (n, text) => {
    expect(formatCount(n)).toBe(text);
  });

  it.each([[0, "0 ms"], [44.4, "44 ms"], [999.7, "1 s"], [1240, "1.2 s"], [90_000, "1.5 min"], [7_200_000, "2 h"]])("writes %d ms as %s", (n, text) => {
    expect(formatTook(n)).toBe(text);
  });

  it("never says all or none of a part that is neither", () => {
    expect(formatShare(0, 10)).toBe("0%");
    expect(formatShare(1, 1_000_000)).toBe("under 0.1%");
    expect(formatShare(999_999, 1_000_000)).toBe("99.9%");
    expect(formatShare(7, 7)).toBe("100%");
    expect(formatShare(0, 0)).toBe("0%");
  });
});

describe("the lines behind a chart", () => {
  it.each([[0, [0, 1]], [5455, [0, 2000, 4000, 6000]], [0.3, [0, 0.1, 0.2, 0.3]], [870, [0, 500, 1000]]])("for %d", (largest, lines) => {
    expect(ticks(largest)).toEqual(lines);
  });

  it("are whole for things that are counted", () => {
    expect(ticks(2, true)).toEqual([0, 1, 2]);
  });

  it("are whole sizes for files", () => {
    const GB = 1024 ** 3;
    expect(byteTicks(430 * GB)).toEqual([0, 200 * GB, 400 * GB, 600 * GB]);
  });
});

describe("a line", () => {
  it("stops where nothing was measured instead of falling to zero", () => {
    expect(linePath([0, 10, null, 5, 5], 10)).toBe("M10.00 100.00L30.00 0.00M70.00 50.00L90.00 50.00");
  });

  it("knows the values it cannot show", () => {
    expect(lonePoints([1, null, 2, 3, null, 0])).toEqual([0, 5]);
    expect(lonePoints([4])).toEqual([0]);
  });

  it("labels as many moments as fit, the last among them", () => {
    expect(labelled(7, 480, 6)).toEqual([0, 1, 2, 3, 4, 5, 6]);
    expect(labelled(30, 290, 6)).toEqual([5, 13, 21, 29]);
    expect(labelled(1, 0, 6)).toEqual([0]);
  });
});

describe("a figure against the time before", () => {
  const than = (value: number, before: number | null, more = {}) => compare({ value, before, format: String, ...more });

  it("says how much and which way", () => {
    expect(than(112, 100)).toEqual({ text: "12% more", direction: "up", tone: undefined });
    expect(than(80, 100, { good: "down", words: ["slower", "faster"] })).toEqual({ text: "20% faster", direction: "down", tone: "ok" });
    expect(than(120, 100, { good: "down" }).tone).toBe("bad");
  });

  it("does not make a percentage of nothing or of very little", () => {
    expect(than(5, null)).toEqual({ text: "Nothing earlier to compare with" });
    expect(than(5, 0)).toEqual({ text: "None before" });
    expect(than(0, 0)).toEqual({ text: "The same as before" });
    expect(than(1001, 1000)).toEqual({ text: "The same as before" });
    expect(than(9, 2).text).toBe("It was 2 before");
    expect(than(90_000, 100).text).toBe("much more");
  });
});

describe("a week by hour", () => {
  const week = (fill: number | null | undefined) => Array.from({ length: 168 }, () => fill);

  it("tells none, not measured and not yet apart", () => {
    const values = week(0);
    values[0] = null;
    values[1] = undefined;
    values[26] = 7;
    const cells = weekCells(values, 1);
    expect(cells.slice(0, 3).map((c) => c.value)).toEqual([null, undefined, 0]);
    expect(cells[26]).toMatchObject({ day: 1, hour: 2, value: 7, name: "Tuesday, 2 AM to 3 AM" });
  });

  it("adds three hours together for a finger, from those that were measured", () => {
    const values = week(1);
    values[1] = null;
    values[165] = values[166] = values[167] = undefined;
    const cells = weekCells(values, 3);
    expect(cells).toHaveLength(56);
    expect(cells[0]!.value).toBe(2);
    expect(cells[55]).toMatchObject({ value: undefined, name: "Sunday, 9 PM to 12 AM" });
  });

  it("shades one call as something", () => {
    expect([level(0, 100), level(1, 100), level(100, 100)]).toEqual([0, 1, 5]);
  });
});
