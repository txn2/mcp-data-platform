import { describe, expect, it } from "vitest";

import { alike, EMPTY_LIST, fitColumns, fromAddress, pick, pickPage, readDays, readMoments, sameLook, sayDays, sayFilter, sayFound, sayDirection, sayTotal, splitName, spreadColumns, startsAt, toAddress, writeDays, type ListState, writeMoments } from "./list";

const ASSETS = ["asset", "assets"] as const;

describe("the address of a list", () => {
  it("gives the same list back", () => {
    const state: ListState = { q: "north & south", filters: { owner: ["a@b.co", "c, d"], kind: ["Data"] }, sort: { key: "updated", dir: "desc" }, flipped: ["size"], page: 3, layout: "pictures", view: "mine" };
    expect(fromAddress(toAddress(state))).toEqual(state);
  });

  it("is empty for a list as it opens, and keeps what is not the list's", () => {
    expect(toAddress(EMPTY_LIST)).toBe("");
    expect(toAddress(EMPTY_LIST, "?tab=files&q=old&f.kind=Data&page=2")).toBe("?tab=files");
  });

  it("does not trust what a person typed in it", () => {
    expect(fromAddress("?page=-4&layout=x&f.kind=").page).toBe(1);
    expect(fromAddress("?page=2.7").page).toBe(2);
  });

  it("keeps the choice of what is not filled in", () => {
    const state = { ...EMPTY_LIST, filters: { by: [""] } };
    expect(fromAddress(toAddress(state))).toEqual(state);
  });
});

describe("sameLook", () => {
  it("does not count the order things were ticked in", () => {
    const a = { ...EMPTY_LIST, filters: { kind: ["Data", "Image"], owner: [] } };
    expect(sameLook(a, { ...EMPTY_LIST, filters: { kind: ["Image", "Data"] } })).toBe(true);
    expect(sameLook(a, { ...a, q: "x" })).toBe(false);
  });
});

describe("how many", () => {
  it("is exact, or says that it is not", () => {
    expect(sayTotal(1, ASSETS)).toBe("1 asset");
    expect(sayFound({ total: 138, narrowed: false }, ASSETS)).toBe("138 assets");
    expect(sayFound({ total: 10_000, atLeast: true, narrowed: false }, ASSETS)).toBe("More than 10,000 assets");
    expect(sayFound({ total: 1, all: 138, narrowed: true, best: true }, ASSETS)).toBe("1 of 138 assets, best matches first");
    expect(sayFound({ total: 0, all: 1, narrowed: true, best: true }, ASSETS)).toBe("0 of 1 assets");
    expect(sayFound({ total: 12, narrowed: true }, ASSETS)).toBe("12 assets");
  });
});

describe("splitName", () => {
  it("keeps the end that tells names apart", () => {
    expect(splitName("Quarterly sales for every store, north 2026-01")).toEqual(["Quarterly sales for every store, north ", "2026-01"]);
    expect(splitName("Short name")).toEqual(["Short name", ""]);
    expect(splitName("regional-operations-and-store-support").join("")).toBe("regional-operations-and-store-support");
  });
});

describe("columns", () => {
  const columns = [{ id: "kind", width: 100 }, { id: "owner", width: 150 }, { id: "tags", width: 170 }, { id: "size", width: 80, number: true }];

  it("shows what fits, the asked for one first, in the listed order", () => {
    expect(fitColumns(columns, 260).shown.map((c) => c.id)).toEqual(["kind", "owner"]);
    expect(fitColumns(columns, 260, ["size"]).shown.map((c) => c.id)).toEqual(["kind", "size"]);
    expect(fitColumns(columns, 0).left).toHaveLength(4);
  });

  it("finds what is the same on every row, of two rows or more", () => {
    const rows = [{ kind: "Data", owner: "a" }, { kind: "Data", owner: "b" }];
    const text = (c: "kind" | "owner", r: (typeof rows)[0]) => r[c];
    expect(alike(["kind", "owner"], rows, text)).toEqual(["kind"]);
    expect(alike(["kind", "owner"], rows.slice(1), text)).toEqual([]);
  });

  it("never spreads past the room there is", () => {
    const widths = spreadColumns(columns, 1400, { nameLetters: 30, nameMin: 230, letters: (c) => (c.id === "tags" ? 60 : 5) });
    expect(Object.values(widths).reduce((a, b) => a + b, 0)).toBeLessThanOrEqual(1400 - 230);
    expect(widths.tags).toBeGreaterThan(widths.owner!);
    expect(widths.size).toBe(80);
    expect(spreadColumns(columns, 500, { nameLetters: 30, nameMin: 230, letters: () => 5 }).kind).toBe(100);
  });
});

describe("choosing rows", () => {
  const ids = ["a", "b", "c", "d"];
  it("takes one, or all up to the last one", () => {
    expect([...pick(ids, new Set(["a"]), "c", "a")]).toEqual(["a", "b", "c"]);
    expect([...pick(ids, new Set(ids), "b", "d")]).toEqual(["a"]);
    expect([...pick(ids, new Set(), "b", "gone")]).toEqual(["b"]);
  });
  it("leaves other pages alone", () => {
    expect([...pickPage(ids, new Set(["z", "a"]))]).toEqual(["z", "a", "b", "c", "d"]);
    expect([...pickPage(ids, new Set(["z", ...ids]))]).toEqual(["z"]);
  });
});

describe("filters in words", () => {
  it("names two and counts the rest", () => {
    expect(sayFilter("Owner", ["p", "s", "x", "y"], (v) => v.toUpperCase())).toBe("Owner: P or S or 2 more");
  });
  it("says days, whichever was chosen first", () => {
    expect(sayDays("2026-03-09..2026-03-02", "2026")).toBe("Mar 2 to Mar 9");
    expect(sayDays("2026-03-09..2026-03-09", "2026")).toBe("Mar 9");
    expect(sayDays("..2025-03-09", "2026")).toBe("until Mar 9, 2025");
    expect(sayFilter("When", ["2025-03-09.."])).toContain("from Mar 9");
    expect(readDays("Data")).toBeNull();
    expect(writeDays("", "")).toEqual([]);
  });
  it("says an hour that a bar of a chart led to, which is not days", () => {
    const at = (day: number, hour: number) => new Date(2026, 11, day, hour);
    const hour = writeMoments(at(24, 14), at(24, 15));
    expect(sayFilter("When", [hour])).toMatch(/^When: Dec 24(, \d{4})?, 2:00\sPM to 3:00\sPM$/);
    expect(sayDays(writeMoments(at(24, 23), at(25, 0)))).toMatch(/11:00\sPM to 12:00\sAM$/);
    expect(sayDays(writeMoments(at(24, 18), at(25, 6)))).toMatch(/ to Dec 25(, \d{4})?, 6:00\sAM$/);
    expect(readDays(hour)).toBeNull();
    expect(readMoments("2026-12-24T14:00:00Z..")).toBeNull();
  });
});

it("starts at the problems where a column says how something stands", () => {
  expect([startsAt("trouble"), sayDirection("trouble", "asc"), sayDirection("trouble", "desc")]).toEqual(["asc", "Problems first", "Problems last"]);
  expect((["text", "time", "amount"] as const).map(startsAt)).toEqual(["asc", "desc", "desc"]);
});
