import { describe, expect, it } from "vitest";

import { levelOf, levelProblem, sayAmount, sayLevel, thresholdsOf, turnedOff, type LevelSpec } from "./levelWords";
import { sayTime } from "./say";

const spec = (more: Partial<LevelSpec> = {}): LevelSpec => ({ id: "used", label: "Room that is used", short: "used room", help: "", unit: "%", max: 100, ...more });

describe("the levels of an alert", () => {
  it("are empty where the server has 0, and 0 again when saved", () => {
    expect(levelOf({ warning: 75, critical: 0 })).toEqual({ warn: 75, critical: null });
    expect(levelOf(undefined)).toEqual({ warn: null, critical: null });
    expect(thresholdsOf({ warn: null, critical: 90 })).toEqual({ warning: 0, critical: 90 });
  });

  it("read as a sentence, one in the singular", () => {
    expect(sayLevel({ warn: 75, critical: 90 }, "%")).toBe("warn at 75%, critical at 90%");
    expect(sayLevel({ warn: null, critical: null }, "%")).toBe("off");
    expect(sayAmount(1, "indexes")).toBe("1 index");
    expect(sayAmount(1800, "seconds")).toBe("1,800 seconds");
  });

  it("have the critical one after the warning, whichever way is worse", () => {
    expect(levelProblem(spec(), 75, 75)).toContain("higher than the warning, 75%");
    expect(levelProblem(spec(), 75, 90)).toBe("");
    expect(levelProblem(spec({ low: true, unit: "days" }), 30, 40)).toContain("lower than the warning, 30 days");
    expect(levelProblem(spec({ low: true }), 30, 7)).toBe("");
    expect(levelProblem(spec({ equal: true }), 1, 1)).toBe("");
    expect(levelProblem(spec(), null, 1)).toBe("");
  });

  it("are asked about when all of a level is emptied", () => {
    const set = { warn: 75, critical: null };
    const off = { warn: null, critical: null };
    expect(turnedOff([spec()], () => set, () => off)[0]?.text).toBe("Nobody is told any more about: Room that is used.");
    expect(turnedOff([spec()], () => set, () => ({ warn: 80, critical: null }))).toEqual([]);
    expect(turnedOff([spec()], () => off, () => off)).toEqual([]);
  });
});

describe("a length of time", () => {
  it("is said exactly, since it is what gets saved", () => {
    expect(sayTime(5400)).toBe("1 hour 30 minutes");
    expect(sayTime(86_400)).toBe("1 day");
    expect(sayTime(0)).toBe("0 seconds");
    expect(sayTime(null)).toBe("empty");
  });
});
