import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { nearDay, sayDay, sayNext } from "./workWords";

const now = new Date("2026-12-24T20:00:00Z");
const zone = process.env.TZ;

describe.each([["America/Los_Angeles", "Dec 10"], ["Asia/Tokyo", "Dec 11"], ["UTC", "Dec 11"]])("days in %s", (tz, made) => {
  beforeEach(() => { process.env.TZ = tz; });
  afterEach(() => {
    if (zone === undefined) delete process.env.TZ;
    else process.env.TZ = zone;
  });

  it("a moment is on the reader's day, as in the history beside it", () => {
    expect(sayDay("2026-12-11T07:20:00Z", now)).toBe(made);
  });

  it("a day that was chosen is the same day for everyone", () => {
    expect(sayDay("2026-12-11", now)).toBe("Dec 11");
    expect(nearDay("2026-12-26", new Date(2026, 11, 25, 23, 30))).toBe("tomorrow");
  });
});

describe("what comes next", () => {
  const thursday = new Date(2026, 11, 24, 12);
  it.each([
    ["2026-12-23", true, "Overdue since yesterday"],
    ["2026-12-18", true, "Overdue since Friday"],
    ["2026-12-17", true, "Overdue since December 17"],
    ["2026-12-24", false, "Due today"],
    ["2026-12-28", false, "Due Monday"],
    ["2027-01-08", false, "Due January 8, 2027"],
    [undefined, false, ""],
  ])("%s", (due, late, says) => expect(sayNext({ due, late }, thursday)).toBe(says));
});
