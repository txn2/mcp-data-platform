import { describe, expect, it } from "vitest";

import { checkFrom, checkTo, momentsFrom, sayBefore, sayRange, forEach, stepName, stillOpen } from "./chartTime";

const today = "2026-12-22";
const limits = { today, longest: 90 };

describe("the time a page is about", () => {
  it("is said with what it is compared with", () => {
    expect(sayRange({ key: "1h" }, today)).toBe("Last hour");
    expect(sayRange({ key: "7d" }, today)).toBe("Last 7 days");
    expect(sayBefore({ key: "7d" })).toBe("Compared with the previous 7 days");
    expect(sayRange({ key: "own", from: "2025-12-30", to: "2026-01-02" }, today)).toBe("Dec 30, 2025 to Jan 2");
    expect(sayBefore({ key: "own", from: "2026-12-03", to: "2026-12-03" })).toBe("Compared with the previous day");
  });

  it("refuses days that cannot be shown, and says which can", () => {
    expect(checkFrom("2026-12-23", limits)).toMatch(/up to today/);
    expect(checkFrom("2026-11-01", { ...limits, keeps: 30 })).toBe("Data is kept for 30 days. Select a date from Nov 23 onwards.");
    expect(checkFrom("2026-11-23", { ...limits, keeps: 30 })).toBe("");
    expect(checkTo("2026-12-19", "2026-12-13", limits)).toMatch(/before the start date/);
    expect(checkTo("2026-01-01", "2026-12-22", limits)).toBe("The range has 356 days. The limit is 90.");
    expect(checkTo("2026-12-22", "2026-12-22", limits)).toBe("");
  });
});

describe("the moments of a chart", () => {
  const hours = (n: number, step = 1) => Array.from({ length: n }, (_, i) => new Date(Date.UTC(2026, 11, 22, 0) + i * step * 3_600_000).toISOString());

  it("are named by their step", () => {
    expect([300_000, 900_000, 3_600_000, 86_400_000].map(stepName)).toEqual(["five minutes", "15 minutes", "hour", "day"]);
    expect(stillOpen("15 minutes")).toBe("The last 15 minutes are incomplete.");
    expect(stillOpen("day")).toBe("The last day is incomplete.");
  });

  it("say the last one is not over only while it runs", () => {
    const starts = hours(3);
    const during = momentsFrom(starts, Date.parse(starts[2]!) + 60_000);
    expect(during.step).toBe("hour");
    expect([forEach("day"), forEach("five minutes"), forEach("6 hours")]).toEqual(["Per day", "Per five minutes", "Per 6 hours"]);
    expect(during.moments.map((m) => m.open)).toEqual([false, false, true]);
    expect(momentsFrom(starts, Date.parse(starts[2]!) + 4_000_000).moments[2]!.open).toBe(false);
  });

  it("are days when a day apart, also when the clocks change", () => {
    expect(momentsFrom(hours(3, 24)).step).toBe("day");
    expect(momentsFrom(["2026-03-07T06:00:00Z", "2026-03-08T06:00:00Z", "2026-03-09T05:00:00Z"]).step).toBe("day");
  });

  it("can be one or none", () => {
    expect(momentsFrom([]).moments).toEqual([]);
    expect(momentsFrom(hours(1)).moments).toHaveLength(1);
  });
});
