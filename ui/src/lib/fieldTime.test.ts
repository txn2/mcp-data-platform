import { describe, expect, it } from "vitest";
import { momentOf, sayMoment, wallTime } from "./fieldTime";

const CHICAGO = "America/Chicago";

describe("momentOf", () => {
  it.each([
    ["2026-12-24T09:00", CHICAGO, "2026-12-24T15:00:00.000Z"],
    ["2026-07-01T09:00", CHICAGO, "2026-07-01T14:00:00.000Z"],
    ["2026-07-01T09:00", "Asia/Kolkata", "2026-07-01T03:30:00.000Z"],
    ["2026-07-01T09:00", "UTC", "2026-07-01T09:00:00.000Z"],
  ])("%s in %s is %s", (wall, zone, iso) => {
    const m = momentOf(wall, zone)!;
    expect(m.at.toISOString()).toBe(iso);
    expect([m.skipped, m.twice]).toEqual([false, false]);
    expect(wallTime(m.at, zone)).toBe(wall);
  });
  it("knows a time the clocks jump over", () => expect(momentOf("2026-03-08T02:30", CHICAGO)!.skipped).toBe(true));
  it("takes the first of a time that comes twice", () => {
    const m = momentOf("2026-11-01T01:30", CHICAGO)!;
    expect(m.twice).toBe(true);
    expect(m.at.toISOString()).toBe("2026-11-01T06:30:00.000Z");
  });
  it.each(["", "2026-12", "tomorrow"])("refuses %j", (wall) => expect(momentOf(wall, CHICAGO)).toBeNull());
});

describe("sayMoment", () => {
  const m = momentOf("2026-12-24T09:00", CHICAGO)!;
  it("names the place", () => expect(sayMoment(m, CHICAGO, CHICAGO)).toBe("Thursday, December 24, 2026 at 9:00 AM in Chicago."));
  it("says the reader's own time when it differs", () => expect(sayMoment(m, CHICAGO, "Europe/Paris")).toContain("That is Thu 4:00 PM in your time zone"));
});
