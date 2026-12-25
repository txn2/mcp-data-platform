import { describe, expect, it } from "vitest";

import { stepOf, today } from "./address";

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
