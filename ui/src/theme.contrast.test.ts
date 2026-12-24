import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";

// Every text color, on every surface it is used on, in both themes (#3265).
// The values are read from theme.css, so a changed color is measured again.
const css = readFileSync(resolve(__dirname, "theme.css"), "utf8");

function tokens(selector: string): Record<string, string> {
  const start = css.indexOf(`  ${selector} {\n    --background`);
  expect(start, `${selector} holds the palette`).toBeGreaterThan(-1);
  const body = css.slice(start, css.indexOf("\n  }", start));
  return Object.fromEntries([...body.matchAll(/--([\w-]+):\s*([\d.]+ [\d.]+% [\d.]+%);/g)].map((m) => [m[1], m[2]]));
}

function luminance(hsl: string): number {
  const [h, s, l] = hsl.split(" ").map((v) => parseFloat(v)) as [number, number, number];
  const a = (s / 100) * Math.min(l / 100, 1 - l / 100);
  const channel = (n: number) => {
    const k = (n + h / 30) % 12;
    const v = l / 100 - a * Math.max(-1, Math.min(k - 3, 9 - k, 1));
    return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * channel(0) + 0.7152 * channel(8) + 0.0722 * channel(4);
}

function ratio(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x) as [number, number];
  return (hi + 0.05) / (lo + 0.05);
}

const plain = ["card", "background", "accent", "selected"];
const USED: [ink: string, surfaces: string[], least: number][] = [
  ["foreground", [...plain, "muted"], 4.5],
  ["soft-foreground", [...plain, "muted"], 4.5],
  ["muted-foreground", [...plain, "muted", "warn-surface"], 4.5],
  ["link", [...plain, "warn-surface", "error-surface"], 4.5],
  ["primary-foreground", ["primary"], 4.5],
  ["destructive-foreground", ["destructive-fill"], 4.5],
  ["ok", plain, 4.5],
  ["warn", [...plain, "warn-surface"], 4.5],
  ["destructive", [...plain, "error-surface"], 4.5],
  ["primary", ["card", "background", "selected"], 3],
  ["input", ["card", "background"], 3],
];

describe("letters on people's pictures", () => {
  const t = tokens(":root");
  it.each([1, 2, 3, 4, 5, 6])("person color %s", (n) => {
    expect(ratio(t["person-ink"]!, t[`person-${n}`]!)).toBeGreaterThanOrEqual(4.5);
  });
});

describe.each([":root", ".dark"])("contrast in %s", (selector) => {
  const t = tokens(selector);
  const cases = USED.flatMap(([ink, on, least]) => on.map((s) => [ink, s, least] as const));
  it.each(cases)("%s on %s is at least %s to 1", (ink, surface, least) => {
    expect(t[ink], ink).toBeDefined();
    expect(t[surface], surface).toBeDefined();
    expect(ratio(t[ink]!, t[surface]!)).toBeGreaterThanOrEqual(least);
  });
});
