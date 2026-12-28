import { describe, expect, it } from "vitest";

import { addDays, dayByKey, daysAhead, daysShown, sayFullDay, sayHeading, sayShown, step } from "./calendarDays";

describe("the days of the calendar (#3657)", () => {
  it("shows the whole weeks of a month, from Monday or from Sunday", () => {
    const monday = daysShown("2026-12-27", "month", "mon");
    expect([monday[0], monday[34], monday.length]).toEqual(["2026-11-30", "2027-01-03", 35]);
    const sunday = daysShown("2026-12-27", "month", "sun");
    expect([sunday[0], sunday[34], sunday.length]).toEqual(["2026-11-29", "2027-01-02", 35]);
    expect(daysShown("2027-02-10", "month", "mon")).toHaveLength(28);
    expect(daysShown("2026-08-01", "month", "mon")).toHaveLength(42);
    expect(sayHeading(monday[0]!)).toBe("Mon");
  });

  it("shows the week of a day, and says both", () => {
    const week = daysShown("2026-12-27", "week", "mon");
    expect(sayShown("2026-12-27", week, "week")).toBe("Dec 21 to Dec 27");
    expect(daysShown("2026-12-27", "week", "sun")[0]).toBe("2026-12-27");
    expect(sayShown("2026-12-27", [], "month")).toBe("December 2026");
    expect(sayFullDay("2026-12-27", "2026-12-27")).toBe("Today, Sunday, December 27");
  });

  it("never asks for more than six weeks, in any month", () => {
    for (let day = "2024-01-31"; day < "2032-01-01"; day = step(day, "month", 1)) {
      const n = daysShown(day, "month", "sun").length;
      expect(n % 7 === 0 && n <= 42 && daysShown(day, "month", "sun").includes(day)).toBe(true);
    }
  });

  it("goes to the first of the next month and the one before, and by weeks", () => {
    expect(step("2026-12-31", "month", 1)).toBe("2027-01-01");
    expect(step("2027-01-31", "month", 1)).toBe("2027-02-01");
    expect(step("2027-03-31", "month", -1)).toBe("2027-02-01");
    expect(step("2026-12-27", "week", 1)).toBe("2027-01-03");
  });

  it("goes by the arrow keys across the end of a month, a year and a change of the clocks", () => {
    expect(dayByKey("ArrowRight", "2026-12-31")).toBe("2027-01-01");
    expect(dayByKey("ArrowUp", "2027-01-03")).toBe("2026-12-27");
    expect(dayByKey("Enter", "2027-01-03")).toBeUndefined();
    expect(addDays("2026-03-08", 1)).toBe("2026-03-09");
    expect(daysAhead("2026-10-26")[13]).toBe("2026-11-08");
  });
});
