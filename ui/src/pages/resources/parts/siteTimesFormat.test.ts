import { describe, expect, it } from "vitest";
import { hasSiteTimes, siteState, sitesSentence } from "./siteTimesFormat";

// Dates are written on the runner's own clock, as a person types them.
const at = (local: string) => new Date(local).toISOString();
const NOW = new Date("2026-12-22T12:00");

describe("siteState", () => {
  it("is nothing for a file always shown, before or after its start", () => {
    expect(siteState({}, NOW)).toBeNull();
    expect(siteState({ visible_from: at("2026-12-01T08:00") }, NOW)).toBeNull();
  });
  it("says when a waiting file shows, with the year when it is another", () => {
    expect(siteState({ visible_from: at("2026-12-24T08:00") }, NOW)).toEqual({ kind: "waiting", variant: "info", label: "Shows Dec 24, 8:00 AM" });
    expect(siteState({ visible_from: at("2027-03-01T08:00") }, NOW)?.label).toBe("Shows Mar 1, 2027, 8:00 AM");
  });
  it("says until when a file shows and since when it is hidden", () => {
    expect(siteState({ visible_until: at("2026-12-28T17:00") }, NOW)?.label).toBe("Showing until Dec 28");
    expect(siteState({ visible_from: at("2026-11-01T08:00"), visible_until: at("2026-12-01T08:00") }, NOW)).toEqual({ kind: "ended", variant: "muted", label: "Hidden since Dec 1" });
    expect(siteState({ visible_until: NOW.toISOString() }, NOW)?.kind).toBe("ended");
  });
});

it("names the sites that make a page from a file", () => {
  expect(sitesSentence({ names: [], others: true })).toBe("A site makes a page from this file.");
  expect(sitesSentence({ names: ["a", "b", "c"], others: false })).toBe("The sites a, b and c make pages from this file.");
  expect(hasSiteTimes({})).toBe(false);
  expect(hasSiteTimes({ visible_from: at("2027-03-01T08:05") })).toBe(true);
});
