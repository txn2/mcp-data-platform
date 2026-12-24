import { describe, expect, it, vi } from "vitest";
import { stepsIn } from "./stepsIn";

describe("stepsIn", () => {
  it("opens the row before and the row after", () => {
    const open = vi.fn();
    const steps = stepsIn(["a", "b", "c"], "b", open)!;
    expect([steps.at, steps.total]).toEqual([1, 3]);
    steps.onStep(1);
    steps.onStep(-1);
    expect(open.mock.calls).toEqual([["c"], ["a"]]);
  });

  it("goes nowhere past either end", () => {
    const open = vi.fn();
    stepsIn(["a", "b"], "a", open)!.onStep(-1);
    stepsIn(["a", "b"], "b", open)!.onStep(1);
    expect(open).not.toHaveBeenCalled();
  });

  it("offers nothing for a row that is no longer listed", () => {
    expect(stepsIn(["a"], "z", vi.fn())).toBeUndefined();
  });
});
