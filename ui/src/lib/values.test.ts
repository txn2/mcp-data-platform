import { describe, expect, it } from "vitest";

import { STATUS_WORDS, toneOf } from "./status";
import { sayCount, sayDate, sayDateAndHour, sayDuration, sayWeekday, sayWhen, shortId } from "./values";

const NOW = new Date(2026, 11, 22, 16, 10);
const back = (minutes: number) => new Date(NOW.getTime() - minutes * 60_000);

describe("sayWhen", () => {
  it.each([
    [0.5, "just now"],
    [-0.5, "in a moment"],
    [59, "59 min ago"],
    [60, "1 hour ago"],
    [-190, "in 3 hours"],
    [16 * 60, "16 hours ago"],
    [17 * 60, "yesterday"],
    [-1300, "tomorrow"],
    [7 * 1440, "7 days ago"],
    [8 * 1440, "Dec 14"],
    [366 * 1440, "Dec 21, 2025"],
  ])("%s minutes back is %s", (minutes, words) => {
    expect(sayWhen(back(minutes), NOW)).toBe(words);
  });

  it("says hours, not yesterday, for a late evening seen just after midnight", () => {
    expect(sayWhen(new Date(2026, 11, 21, 22, 30), new Date(2026, 11, 22, 1, 0))).toBe("2 hours ago");
  });
});

it.each([
  [380, "380 ms"],
  [999.7, "1 s"],
  [8420, "8.4 s"],
  [9960, "10 s"],
  [59_700, "1 min"],
  [200_000, "3 min 20 s"],
  [3_600_000, "1 h"],
  [7_500_000, "2 h 5 min"],
  [266_400_000, "3 days 2 h"],
])("sayDuration(%s) is %s", (ms, words) => expect(sayDuration(ms)).toBe(words));

it.each([
  [0, "0"],
  [481_204, "481,204"],
  [14_820_344, "14.8 million"],
  [2_000_000, "2 million"],
  [999_960_000, "1 billion"],
])("sayCount(%s) is %s", (n, words) => expect(sayCount(n)).toBe(words));

it("shows both ends of a long identifier and all of a short one", () => {
  expect(shortId("run_4f2a91c04c1e88b7")).toBe("run_4f2a…88b7");
  expect(shortId("W-142")).toBe("W-142");
});

it("gives one word one tone, wherever it is listed", () => {
  const seen = new Map<string, string>();
  for (const { word, tone } of STATUS_WORDS.flatMap((g) => g.words)) {
    expect(seen.get(word) ?? tone, word).toBe(tone);
    seen.set(word, tone);
  }
  expect(toneOf("Failed")).toBe("bad");
  expect(toneOf("no such word")).toBe("off");
});

describe("a day in a sentence", () => {
  const now = new Date(2026, 11, 24);
  it("has its year only when that is another one", () => {
    expect(sayDate(new Date(2026, 11, 3, 15, 18), now)).toBe("December 3");
    expect(sayDate(new Date(2025, 0, 2), now)).toBe("January 2, 2025");
    expect(sayWeekday(new Date(2027, 2, 1))).toBe("Monday, March 1");
    expect(sayDateAndHour(new Date(2026, 11, 3, 15, 18), now)).toMatch(/^December 3, 3:18\sPM$/);
  });
});
