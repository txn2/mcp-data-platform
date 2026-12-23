import { describe, expect, it } from "vitest";
import { INCOMPLETE, hasSiteTimes, localInput, siteState, siteTime, sitesSentence, timesProblem, timesUpdate } from "./siteTimesFormat";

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

describe("the times form", () => {
  it("holds a stored time on the reader's clock and sends an instant", () => {
    expect(localInput(at("2027-03-01T08:05"))).toBe("2027-03-01T08:05");
    expect(localInput()).toBe("");
    expect(siteTime(at("2026-03-01T08:05"), NOW)).toBe("Mar 1, 8:05 AM");
    expect(timesUpdate({}, { from: "2027-03-01T08:05", until: "" })).toEqual({ visible_from: at("2027-03-01T08:05") });
  });
  it("refuses a time partly typed", () => {
    expect(timesProblem({ from: INCOMPLETE, until: "" }).from).toMatch(/Finish the date/);
    expect(timesProblem({ from: "2027-03-01T08:05", until: INCOMPLETE }).until).toMatch(/Finish the date/);
    expect(timesUpdate({ visible_from: at("2027-03-01T08:05") }, { from: INCOMPLETE, until: "" })).toHaveProperty("error");
    expect(timesProblem({ from: "2027-03-01T08:05", until: "2027-03-01T08:05" }).until).toMatch(/before Show from/);
  });
});

it("names the sites that make a page from a file", () => {
  expect(sitesSentence({ names: [], others: true })).toBe("A site makes a page from this file.");
  expect(sitesSentence({ names: ["a", "b", "c"], others: false })).toBe("The sites a, b and c make pages from this file.");
  expect(hasSiteTimes({})).toBe(false);
  expect(hasSiteTimes({ visible_from: at("2027-03-01T08:05") })).toBe(true);
});
