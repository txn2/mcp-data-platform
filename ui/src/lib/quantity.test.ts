import { describe, expect, it } from "vitest";
import { DURATION, SIZE, bestUnit, outside, parseNumber, readQuantity, sayLimits, sayQuantity } from "./quantity";

describe("parseNumber", () => {
  it.each([["100,000", 100000], ["100 000", 100000], ["1,5", 1.5], ["1,234.5", 1234.5], [" 7 ", 7], ["-3", -3], [".5", 0.5]])(
    "reads %j as %d", (text, n) => expect(parseNumber(text)).toBe(n));
  it.each(["", "ten", "1.2.3", "5h", "1,2,3"])("refuses %j", (text) => expect(parseNumber(text)).toBeNaN());
});

describe("sayQuantity", () => {
  it.each([[60, "1 minute"], [90, "90 seconds"], [90.5, "1.508 minutes"], [259200, "3 days"], [604800, "1 week"], [1, "1 second"]])(
    "says %d seconds as %s", (n, text) => expect(sayQuantity(n, DURATION)).toBe(text));
  it("says a size", () => expect(sayQuantity(1048576, SIZE)).toBe("1 MB"));
  it("falls back to the smallest unit", () => expect(bestUnit(10, SIZE).id).toBe("KB"));
});

describe("readQuantity", () => {
  it.each([["72h", 259200], ["1 hour 30 minutes", 5400], ["2 hrs", 7200], ["1.5 days", 129600], ["1,000 s", 1000]])(
    "reads %j as %d seconds", (text, n) => expect(readQuantity(text, DURATION)).toBe(n));
  it.each([["1.5 GB", 1.5 * 1024 ** 3], ["20m", 20 * 1024 ** 2], ["512 KiB", 512 * 1024]])(
    "reads %j as %d bytes", (text, n) => expect(readQuantity(text, SIZE)).toBe(n));
  it.each(["72", "", "3 parsecs", "h", "5h later", "soon"])("leaves %j alone", (text) =>
    expect(readQuantity(text, DURATION)).toBeNull());
});

describe("limits", () => {
  const say = (n: number) => String(n);
  it("says both, one or none", () => {
    expect(sayLimits({ min: 1, max: 9 }, say)).toBe("from 1 to 9");
    expect(sayLimits({ max: 9 }, say)).toBe("up to 9");
    expect(sayLimits({ min: 1 }, say)).toBe("1 or more");
    expect(sayLimits({}, say)).toBe("");
  });
  it("includes the limits themselves", () => {
    expect([0, 1, 9, 10].map((n) => outside(n, { min: 1, max: 9 }))).toEqual([true, false, false, true]);
  });
});
