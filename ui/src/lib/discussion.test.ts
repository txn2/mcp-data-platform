import { describe, expect, it } from "vitest";

import { withoutMarks, actorsOf, applyFormat, byDay, dayHeading, did, groupRepeats, hourOf, keepFitting, placesOf, takenBack, whyNot, type HistoryEntry } from "./discussion";

const now = new Date(2026, 11, 23, 16, 0);
const at = (minutes: number) => new Date(now.getTime() - minutes * 60_000).toISOString();
const run = (id: string, minutes: number, status: string): HistoryEntry => ({
  id, at: at(minutes), who: { name: "The schedule", kind: "automation" }, did: did`started it`, kind: status === "Done" ? "ok" : "bad", status,
  same: status === "Done" ? "done" : undefined,
});
const all = { words: "", kind: "", who: "" };
const lines = (entries: HistoryEntry[], filter = all) => groupRepeats(keepFitting(entries, filter)).map((l) => l.all.map((e) => e.id).join(""));

describe("a sentence", () => {
  it("marks what is filled in", () => {
    expect(did`gave ${"Sam"} the persona ${"Analyst"}`).toEqual([{ text: "gave " }, { text: "Sam", strong: true }, { text: " the persona " }, { text: "Analyst", strong: true }]);
  });
});

describe("days and hours", () => {
  it("names today, yesterday, and other days with their year only when it differs", () => {
    expect(dayHeading(new Date(2026, 11, 23, 0, 1), now)).toBe("Today");
    expect(dayHeading(new Date(2026, 11, 22, 23, 59), now)).toBe("Yesterday");
    expect(dayHeading(new Date(2026, 11, 9), now)).toBe("Wednesday, December 9");
    expect(dayHeading(new Date(2025, 10, 17), now)).toBe("Monday, November 17, 2025");
  });

  it("says just now for the last minute and the hour after that", () => {
    expect(hourOf(new Date(now.getTime() - 5000), now)).toBe("just now");
    expect(hourOf(new Date(2026, 11, 23, 15, 28), now)).toBe("3:28 PM");
  });
});

describe("repeats", () => {
  const entries = [run("a", 10, "Done"), run("b", 40, "Done"), run("c", 70, "Failed"), run("d", 100, "Done"), run("e", 130, "Done")];

  it("stand on one line, and a failure always stands alone", () => {
    expect(lines(entries)).toEqual(["ab", "c", "de"]);
  });

  it("do not close over a failure that a filter hides", () => {
    expect(lines(entries, { ...all, kind: "ok" })).toEqual(["ab", "de"]);
  });

  it("do not reach into another day, or over another person", () => {
    expect(lines([run("a", 10, "Done"), run("b", 60 * 24, "Done")])).toEqual(["a", "b"]);
    expect(lines([run("a", 10, "Done"), { ...run("b", 20, "Done"), who: { name: "Priya" } }])).toEqual(["a", "b"]);
  });

  it("are put under their day", () => {
    expect(byDay(groupRepeats(keepFitting([run("a", 10, "Done"), run("b", 60 * 24, "Done")], all)), now).map((d) => d.day)).toEqual(["Today", "Yesterday"]);
  });
});

describe("finding", () => {
  const run: HistoryEntry = { id: "t", at: at(5), who: { name: "Lena", email: "l@example.com" }, did: did`started it`, kind: "run", status: "Failed", why: "The web shop did not answer" };
  const change: HistoryEntry = { id: "c", at: at(9), who: { name: "Priya" }, did: did`changed the ${"tags"}`, kind: "tags", what: "tags", before: "sales", after: "receipts" };

  it("looks in names, sentences, reasons and values, for every word", () => {
    expect(lines([run, change], { ...all, words: "SHOP lena" })).toEqual(["t"]);
    expect(lines([run, change], { ...all, words: "receipts priya" })).toEqual(["c"]);
    expect(lines([run, change], { ...all, words: "receipts lena" })).toEqual([]);
  });

  it("offers everyone who did something, and finds both", () => {
    expect(actorsOf([run, change]).map((a) => a.who.name)).toEqual(["Lena", "Priya"]);
    expect(lines([run, change], { ...all, who: "person:l@example.com" })).toEqual(["t"]);
  });

  it("marks each place once", () => {
    expect(placesOf("Web shop, webshop", "web webs")).toEqual([{ from: 0, to: 3 }, { from: 10, to: 14 }]);
    expect(placesOf("İ web", "web")).toEqual([]);
  });
});

it("putting back takes back only later changes of the same thing", () => {
  const e = (id: string, what: string): HistoryEntry => ({ id, at: at(1), who: {}, did: [], kind: "", what, after: "x" });
  const entries = [e("1", "text"), e("2", "tags"), e("3", "text"), e("4", "text")];
  expect(takenBack(entries, entries[2]!).map((x) => x.id)).toEqual(["1"]);
});

describe("formatting", () => {
  const bold = { before: "**", after: "**", placeholder: "bold" };
  const list = { before: "- ", after: "", placeholder: "item", line: true };

  it("goes on, and comes off again", () => {
    const on = applyFormat("make this loud", 10, 14, bold);
    expect(on).toEqual({ text: "make this **loud**", start: 12, end: 16 });
    expect(applyFormat(on.text, on.start, on.end, bold)).toEqual({ text: "make this loud", start: 10, end: 14 });
  });

  it("puts a mark on each whole line, and takes it off", () => {
    const on = applyFormat("a\nbc", 0, 3, list);
    expect(on.text).toBe("- a\n- bc");
    expect(applyFormat(on.text, 0, on.text.length, list).text).toBe("a\nbc");
    expect(applyFormat("some words", 5, 5, list).text).toBe("- some words");
  });
});

it("says why something failed in the server’s words, or that no answer came", () => {
  expect(whyNot(new TypeError("Failed to fetch"))).toBe("the connection was lost.");
  expect(whyNot(new Error("this thread was deleted"))).toBe("this thread was deleted.");
  expect(whyNot(undefined)).toBe("the connection was lost.");
});

describe("withoutMarks", () => {
  it.each([
    ["Two tills by **Friday**, see the _plan_.", "Two tills by Friday, see the plan."],
    ["**Fixed** the `join` in v2.", "Fixed the join in v2."],
    ["See [the plan](https://example.com/a_b_c) and ![chart](x.png)", "See the plan and chart"],
    ["## Steps\n> quoted\n- one", "Steps\nquoted\n- one"],
    ["2 * 3 * 4, store_open_date and file_name_2", "2 * 3 * 4, store_open_date and file_name_2"],
    ["**not closed, *nor this", "**not closed, *nor this"],
  ])("%s", (written, said) => expect(withoutMarks(written)).toBe(said));
});
