import { describe, expect, it } from "vitest";
import { lettersApart, nearSections, wordsOf } from "./addressWords";

const SECTIONS = [
  { path: "/", label: "Home" },
  { path: "/assets", label: "Assets" },
  { path: "/feedback", label: "Inbox" },
  { path: "/scratch-tables", label: "Scratch Tables" },
  { path: "/apis", label: "APIs" },
];
const near = (path: string) => nearSections(path, SECTIONS).map((s) => s.label);

describe("lettersApart", () => {
  it.each([["assets", "assets", 0], ["asets", "assets", 1], ["asstes", "assets", 2], ["", "abc", 3], ["abc", "", 3]])("%s and %s", (a, b, n) => {
    expect(lettersApart(a, b)).toBe(n);
  });
});

describe("nearSections", () => {
  it("names a section that is a letter or two off", () => {
    expect(near("/asets/weekly-sales")).toEqual(["Assets"]);
    expect(near("/scratch-table")).toEqual(["Scratch Tables"]);
    expect(near("/Assets")).toEqual(["Assets"]);
  });
  it("knows a section by its address as well as its name", () => {
    expect(near("/inbx")).toEqual(["Inbox"]);
    expect(near("/feedbak")).toEqual(["Inbox"]);
  });
  it("guesses nothing from what is far, short or endless", () => {
    expect(near("/zebra")).toEqual([]);
    expect(near("/as")).toEqual([]);
    expect(near("/")).toEqual([]);
    expect(near(`/${"a".repeat(5000)}`)).toEqual([]);
  });
});

describe("wordsOf", () => {
  it.each([
    ["/asets/weekly-sales", "weekly sales"],
    ["/assets/9f31c2aa-weekly-sales", "weekly sales"],
    ["/assets/9f31c2aa-1b2c-4d5e-8f90-0123456789ab", ""],
    ["/assets/9f31c2aa-1b2c-4d5e-8f90-0123456789ab-weekly_sales", "weekly sales"],
    ["/asets/weekly-sales-by-store-and-region?x=secret#top", "weekly sales by store"],
    ["/asets/caf%C3%A9%20menu", "café menu"],
    ["/asets/100%-off", "100% off"],
    ["/nonesuch", ""],
    ["/", ""],
  ])("%s", (path, words) => {
    expect(wordsOf(path)).toBe(words);
  });
  it("is never longer than a search needs", () => {
    expect(wordsOf(`/x/${"a".repeat(900)}`)).toHaveLength(80);
  });
});
