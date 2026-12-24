import { describe, expect, it } from "vitest";

import { isMore, rowsNear, searchTree, treeRows, wordsOf, type TreeEntry, type TreeRow } from "./documentTree";

const names = (rows: TreeEntry[]) => rows.map((r) => (isMore(r) ? `+${r.more}` : `${" ".repeat(r.depth)}${r.name}`));
const closed = { opened: {}, limits: {} };

describe("wordsOf", () => {
  it.each([
    [null, "Nothing"],
    ["", "Empty text"],
    [[], "No items"],
    [{}, "No values"],
    ["[REDACTED]", "Hidden, because it may be a secret"],
    [false, "false"],
    [0, "0"],
  ])("says %j as %s", (value, words) => expect(wordsOf(value)).toBe(words));
});

describe("treeRows", () => {
  it("opens small groups at the top, and nothing below them", () => {
    expect(names(treeRows({ a: 1, b: { c: { d: 1 } } }, closed))).toEqual(["a", "b", " c"]);
  });

  it("shows fifty of a group, and how many are left", () => {
    const rows = treeRows(Array.from({ length: 120 }, (_, i) => i), closed);
    expect(rows).toHaveLength(51);
    expect(rows[50]).toMatchObject({ more: 70 });
    expect(treeRows(Array.from({ length: 120 }, (_, i) => i), { opened: {}, limits: { "": 150 } })).toHaveLength(120);
  });

  it("keeps names with a slash in them apart", () => {
    const rows = treeRows({ "a/b": 1, a: { b: 2 } }, closed) as TreeRow[];
    expect(new Set(rows.map((r) => r.path)).size).toBe(3);
  });
});

describe("searchTree", () => {
  const event = { tool: "ask", filters: { region: "north", list: ["region", "x"] }, limit: 5 };

  it("shows only what holds the words, in the groups it is in", () => {
    const { rows, places } = searchTree(event, "region", {});
    expect(names(rows)).toEqual(["filters", " region", " list", "  1"]);
    expect(places.map((p) => p.part)).toEqual(["name", "value"]);
  });

  it("still counts what is in a group the reader closed", () => {
    const { rows, places } = searchTree(event, "region", { "/filters": true });
    expect(names(rows)).toEqual(["filters"]);
    expect(places).toHaveLength(2);
  });

  it("counts a word twice where it stands twice", () => {
    expect(searchTree({ a: "no, no" }, "no", {}).places.map((p) => p.from)).toEqual([0, 4]);
  });

  it("does not take the place in a list for its name", () => {
    expect(searchTree(["a", "b"], "1", {}).places).toEqual([]);
  });
});

it("draws the rows near the place, under the groups that hold them", () => {
  const { rows, places } = searchTree({ stores: Array.from({ length: 1000 }, () => ({ open: true })) }, "open", {});
  const near = rowsNear(rows, places[700]!.path);
  expect(near.length).toBeLessThan(200);
  expect(near[0]!.name).toBe("stores");
  expect(near.some((r) => r.path === places[700]!.path)).toBe(true);
});
