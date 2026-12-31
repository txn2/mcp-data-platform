import { describe, expect, it } from "vitest";

import { askedOf, fileName, mondayOf, readReport, sameReport, spanOf, toReport, writeReport } from "./reportAddress";

describe("the address of a report (#3714)", () => {
  it.each([
    "/work#reports",
    "/work?log=time&show=hours&rows=person&columns=field%3Aactivity&project=prj_web&currency=EUR&dates=last#reports",
    "/projects/prj_web/reports?log=time&dates=all",
    "/work?saved=rep_1&log=work_items&rows=attribute%3Aplanning.department&states=closed&dates=all#reports",
  ])("is read and written alike: %s", (at) => {
    expect(writeReport(at, readReport(at))).toBe(at);
  });

  it("passes over dates and states that there are not", () => {
    expect(readReport("/work?dates=someday&states=lost&other=1#reports")).toEqual({ dates: "month" });
  });

  it("asks for states and the reader's time zone of work items alone", () => {
    expect(askedOf({ dates: "all", states: "closed", saved: "rep_1" }, "work_items")).toEqual({ log: "work_items", states: "closed", project: undefined, tz: Intl.DateTimeFormat().resolvedOptions().timeZone });
    expect(askedOf({ dates: "all", states: "closed" }, "time")).toEqual({ log: "time", project: undefined });
  });

  it("is that of a saved report while its choices are, wherever it was opened", () => {
    const look = { log: "time", rows: "person", dates: "all" } as const;
    const at = toReport({ id: "rep_1", look });
    expect(at).toBe("/work?saved=rep_1&log=time&rows=person&dates=all#reports");
    expect(sameReport(look, readReport(at))).toBe(true);
    expect(sameReport(look, readReport(`${at.split("#")[0]}&columns=month#reports`))).toBe(false);
  });

  it("is the same with the open work items chosen or left to be the first", () => {
    const look = { log: "work_items", rows: "state", dates: "all" } as const;
    expect(sameReport(look, { ...look, states: "open" })).toBe(true);
    expect(sameReport({ ...look, states: "open" }, look)).toBe(true);
    expect(sameReport(look, { ...look, states: "closed" })).toBe(false);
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
