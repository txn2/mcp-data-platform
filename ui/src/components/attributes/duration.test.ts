import { describe, expect, it } from "vitest";

import cases from "../../../../internal/attribute/duration/testdata/durations.json";
import { durationProblem, minutesOf, sayMinutes } from "./duration";

// The server is held to the same file, so that both read what is typed alike.
describe("a length of time", () => {
  it.each(cases.typed)("reads $text", ({ text, minutes, shown }) => {
    expect(minutesOf(text)).toBe(minutes);
    expect(sayMinutes(minutes)).toBe(shown);
    expect(durationProblem(text)).toBe("");
  });

  it.each(cases.noUnit)("asks what %s counts", (text) => {
    expect(minutesOf(text)).toBeNull();
    expect(durationProblem(text)).toMatch(/^Write \S+h for hours or \S+m for minutes\.$/);
  });

  it("names both readings of a number", () => {
    expect(durationProblem("2")).toBe("Write 2h for hours or 2m for minutes.");
    expect(durationProblem("2.5")).toBe("Write 2.5h for hours or 3m for minutes.");
  });

  it.each(cases.refused)("does not read %j", (text) => {
    expect(minutesOf(text)).toBeNull();
    expect(durationProblem(text)).toBe("Write it as 1h 30m, 1.5h, 90m or 1:30.");
  });
});
