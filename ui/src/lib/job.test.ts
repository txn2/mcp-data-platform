import { describe, expect, it } from "vitest";

import { counted, sayStep, sayTook, sayUsual, shareDone } from "./job";

const steps = [{ name: "Reading" }, { name: "Writing", total: 1204, unit: "file" }, { name: "Drawing", total: 1, unit: "page" }];

describe("work that takes a while", () => {
  it("says the step, and counts only what is counted", () => {
    expect(sayStep(steps, 1, 804.7)).toBe("Step 2 of 3: 804 of 1,204 files");
    expect(sayStep(steps, 0, 5)).toBe("Step 1 of 3");
    expect(counted(steps[2]!, 9)).toBe("1 of 1 page");
  });

  it("gives no share when nothing is counted", () => {
    expect(shareDone(steps[0], 5)).toBeNull();
    expect(shareDone(undefined, 5)).toBeNull();
    expect(shareDone(steps[1], 602)).toBe(50);
    expect(shareDone(steps[2], 9)).toBe(100);
  });

  it("says when it takes longer than usual", () => {
    expect(sayUsual("Usually 2 to 3 minutes.", 180, 270)).toBe("Usually 2 to 3 minutes.");
    expect(sayUsual("Usually 2 to 3 minutes.", 180, 271)).toBe("This takes longer than usual. Usually 2 to 3 minutes.");
    expect(sayUsual(undefined, 180, 271)).toBe("It has run for a while, and it is still working.");
    expect(sayUsual(undefined, undefined, 9999)).toBe("");
  });

  it("says how long it took by how it ended", () => {
    expect(sayTook("done", 151_000)).toBe("in 2 min 31 s");
    expect(sayTook("failed", 67_000)).toBe("after 1 min 7 s");
  });
});
