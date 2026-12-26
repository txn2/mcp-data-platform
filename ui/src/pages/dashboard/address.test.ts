import { describe, expect, it } from "vitest";

import { countedIn, stepOf, today } from "./address";

const at = (...moments: string[]) => moments.map((m) => ({ at: m }));

describe("the time one bar stands for", () => {
  const hours = at("2026-12-24T14:00:00Z", "2026-12-24T15:00:00Z", "2026-12-24T16:00:00Z");

  it("is an hour from its start to the start of the next one", () => {
    expect(stepOf(hours, 1, "hour")).toBe("2026-12-24T15:00:00.000Z..2026-12-24T16:00:00.000Z");
  });

  it("is as long for the last bar as for the others, though it is not over", () => {
    expect(stepOf(hours, 2, "hour")).toBe("2026-12-24T16:00:00.000Z..2026-12-24T17:00:00.000Z");
  });

  it("is a day of the reader where the bars are days", () => {
    expect(stepOf([{ at: new Date().toISOString() }], 0, "day")).toContain(today());
  });
});

describe("the time that numbers count, for the list behind them", () => {
  const counted = { from: "2026-12-24T17:00:00-08:00", to: "2026-12-25T16:30:56.163101-08:00" };

  it("is from the first full step until the answer where the time is in hours", () => {
    for (const at of ["1h", "6h", "24h"]) expect(countedIn(at, counted)).toBe("2026-12-25T01:00:00.000Z..2026-12-26T00:30:56.163Z");
  });

  it("stays as it is for days, which a list counts the same way", () => {
    for (const at of ["7d", "90d", "2026-12-01..2026-12-05"]) expect(countedIn(at, counted)).toBe(at);
  });
});
