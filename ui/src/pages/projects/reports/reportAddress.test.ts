import { describe, expect, it } from "vitest";

import { askedOf, fileName, mondayOf, readReport, spanOf, writeReport } from "./reportAddress";

describe("the address of a report (#3714)", () => {
  it.each([
    "/work#reports",
    "/work?log=time&show=hours&rows=person&columns=field%3Aactivity&project=prj_web&currency=EUR&dates=last#reports",
    "/projects/prj_web/reports?log=time&dates=all",
  ])("is read and written alike: %s", (at) => {
    expect(writeReport(at, readReport(at))).toBe(at);
  });

  it("passes over dates that there are not", () => {
    expect(readReport("/work?dates=someday&other=1#reports")).toEqual({ dates: "month" });
  });

  it("asks for the days a choice stands for", () => {
    const now = new Date(2026, 11, 29);
    expect(spanOf("week", now)).toEqual({ from: "2026-12-28", to: "2027-01-03" });
    expect(spanOf("month", now)).toEqual({ from: "2026-12-01", to: "2026-12-31" });
    expect(spanOf("last", new Date(2027, 0, 31))).toEqual({ from: "2026-12-01", to: "2026-12-31" });
    expect(spanOf("all", now)).toEqual({});
  });

  it("starts a week on Monday, also on a Sunday", () => {
    expect(mondayOf(0, new Date(2027, 0, 3))).toBe("2026-12-28");
    expect(mondayOf(-1, new Date(2026, 11, 28))).toBe("2026-12-21");
  });

  it("keeps to the project whose page it is on", () => {
    expect(askedOf({ dates: "all", project: "prj_other" }, "time", "prj_web")).toMatchObject({ log: "time", project: "prj_web" });
  });

  it("names a file that any computer can hold", () => {
    expect(fileName("Time: in/out", "2026-12-29")).toBe("Time in out 2026-12-29.csv");
  });
});
