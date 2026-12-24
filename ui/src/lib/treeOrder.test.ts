import { describe, expect, it } from "vitest";

import { inside, put } from "./boardOrder";
import { altPlace, canStandIn, hits, pathOf, rowsOf, under, type TreeNode } from "./treeOrder";

const n = (id: string, where = "", description?: string): TreeNode => ({ id, in: where, title: `Page ${id}`, description });
/** a / b (c / d (e)) / f */
const PAGES = [n("a"), n("b"), n("c", "b"), n("d", "b", "Gift cards when used"), { ...n("e", "d"), title: "Harbor" }, n("f")];
const drawn = (nodes: TreeNode[], open: string[], text = "") => rowsOf(nodes, new Set(open), text).map((r) => `${r.depth}${r.node.id}`).join(" ");
const all = ["a", "b", "c", "d", "e", "f"];
const alt = (id: string, key: string) => {
  const to = altPlace(PAGES, id, `Arrow${key}`);
  return to && drawn(put(PAGES, id, to), all);
};

describe("a tree", () => {
  it("shows what is open", () => {
    expect(drawn(PAGES, [])).toBe("0a 0b 0f");
    expect(drawn(PAGES, ["b"])).toBe("0a 0b 1c 1d 0f");
    expect(drawn(PAGES, all)).toBe("0a 0b 1c 1d 2e 0f");
  });

  it("finds by name and by description, with what it stands under", () => {
    expect(drawn(PAGES, [], "gift")).toBe("0b 1d");
    expect(drawn(PAGES, [], "harb")).toBe("0b 1d 2e");
    expect(drawn(PAGES, [], "zebra")).toBe("");
    expect(hits(PAGES[3]!, "GIFT card")).toBe(true);
  });

  it("knows the way to a page and what goes with it", () => {
    expect(pathOf(PAGES, "e").map((x) => x.id)).toEqual(["b", "d"]);
    expect(under(PAGES, "b").map((x) => x.id)).toEqual(["c", "d", "e"]);
  });

  it("puts nothing under itself", () => {
    expect(canStandIn(PAGES, "b", "b")).toBe(false);
    expect(canStandIn(PAGES, "b", "e")).toBe(false);
    expect(canStandIn(PAGES, "d", "a")).toBe(true);
    expect(canStandIn(PAGES, "d", "")).toBe(true);
  });

  it("ends when two pages stand under each other", () => {
    const loop = [n("x", "y"), n("y", "x")];
    expect(pathOf(loop, "x").map((p) => p.id)).toEqual(["x", "y"]);
  });

  it("moves with Alt and an arrow, and takes along what is under it", () => {
    expect(alt("b", "Up")).toBe("0b 1c 1d 2e 0a 0f");
    expect(alt("b", "Down")).toBe("0a 0f 0b 1c 1d 2e");
    expect(alt("d", "Right")).toBe("0a 0b 1c 2d 3e 0f");
    expect(alt("d", "Left")).toBe("0a 0b 1c 0d 1e 0f");
    expect([alt("a", "Up"), alt("a", "Right"), alt("a", "Left"), alt("f", "Down")]).toEqual([undefined, undefined, undefined, undefined]);
    expect(inside(put(PAGES, "d", altPlace(PAGES, "d", "ArrowLeft")!), "").map((x) => x.id)).toEqual(["a", "b", "d", "f"]);
  });
});
