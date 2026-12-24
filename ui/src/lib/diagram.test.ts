import { Table2 } from "lucide-react";
import { describe, expect, it } from "vitest";

import { edgePath, findNodes, foldable, layOut, neighbor, pieces, reach, type DiagramEdge, type DiagramNode } from "./diagram";

const node = (id: string, column: number, more: Partial<DiagramNode> = {}): DiagramNode => ({ id, name: id, kind: "Table", icon: Table2, column, ...more });
const edge = (from: string, to: string, more: Partial<DiagramEdge> = {}): DiagramEdge => ({ from, to, ...more });
const none = new Set<string>();
const ids = (l: ReturnType<typeof layOut>) => l.columns.map((c) => c.map((b) => b.id));

/** 300 things in three columns, in groups of twenty. */
const many = Array.from({ length: 300 }, (_, i) => node(`n${i}`, i % 3, { group: `area ${i % 5}`, status: i === 17 ? { word: "Failed" } : undefined }));

describe("where things stand", () => {
  it("puts columns from left to right, whatever their numbers", () => {
    const l = layOut({ nodes: [node("c", 7), node("a", 1), node("b", 3)], edges: [] }, none);
    expect(ids(l)).toEqual([["a"], ["b"], ["c"]]);
    expect(l.columns.map((c) => c[0]!.x)).toEqual([16, 260, 504]);
  });

  it("orders a column so that lines do not cross", () => {
    const l = layOut({ nodes: [node("a", 0), node("b", 0), node("x", 1), node("y", 1)], edges: [edge("a", "y"), edge("b", "x")] }, none);
    const at = (id: string) => l.boxes.get(id)!.y;
    expect(at("a") < at("b")).toBe(at("y") < at("x"));
  });

  it("never puts one box over another", () => {
    const l = layOut({ nodes: many, edges: [] }, new Set(foldable(many)));
    for (const column of l.columns) {
      column.slice(1).forEach((b, i) => expect(b.y - column[i]!.y).toBeGreaterThanOrEqual(56));
      expect(l.height).toBeGreaterThan(column[column.length - 1]!.y + 46);
    }
  });

  it("draws 300 as a few closed groups with counts and failures", () => {
    const l = layOut({ nodes: many, edges: [edge("n0", "n1"), edge("n15", "n1"), edge("n0", "n15")] }, none);
    expect(l.boxes.size).toBe(15);
    expect(l.edges).toHaveLength(1);
    expect(l.boxes.get(l.boxOf.get("n17")!)!.group).toEqual({ key: "2|area 2", name: "area 2", count: 20, failed: 1 });
  });

  it("opens one group and leaves the others", () => {
    const l = layOut({ nodes: many, edges: [] }, new Set(["0|area 0"]));
    expect(l.boxes.size).toBe(34);
    expect([...l.boxes.values()].filter((b) => b.heading)).toHaveLength(1);
  });

  it("leaves a group of eight open", () => {
    const nodes = Array.from({ length: 8 }, (_, i) => node(`n${i}`, 0, { group: "few" }));
    expect(foldable(nodes)).toEqual([]);
    expect(layOut({ nodes, edges: [] }, none).columns[0]![0]!.heading).toMatchObject({ name: "few", closes: false });
  });

  it("can be nothing, and leaves out links to what is not there", () => {
    expect(layOut({ nodes: [], edges: [] }, none).columns).toEqual([]);
    expect(layOut({ nodes: [node("a", 0)], edges: [edge("a", "gone")] }, none).edges).toEqual([]);
  });

  it("adds up what goes along a line, dashed only when all of it starts something", () => {
    const facts = { nodes: [node("a", 0), node("b", 1)], edges: [edge("a", "b", { weight: 2, starts: true }), edge("a", "b", { weight: 3 })] };
    expect(layOut(facts, none).edges).toEqual([{ from: "a", to: "b", starts: false, weight: 5 }]);
  });

  it("bows a line back that goes to its own column or to an earlier one", () => {
    const l = layOut({ nodes: [node("a", 0), node("b", 0)], edges: [edge("a", "b")] }, none);
    expect(edgePath(l.boxes.get("a")!, l.boxes.get("b")!, false)).toMatch(/^M204 .* 264 .* 204 /);
  });
});

describe("what is before and after", () => {
  it("goes through any number of steps and ends in a circle", () => {
    const edges = [edge("a", "b"), edge("b", "c"), edge("c", "a"), edge("c", "d")];
    expect([...reach(edges, "b").after].sort()).toEqual(["a", "c", "d"]);
    expect([...reach([edge("a", "b"), edge("b", "c")], "c").before].sort()).toEqual(["a", "b"]);
  });
});

describe("the arrow keys", () => {
  const l = layOut({ nodes: [node("a", 0), node("b", 0), node("x", 1), node("y", 1), node("z", 2)], edges: [edge("a", "x"), edge("x", "z")] }, none);
  const go = (id: string, key: string) => neighbor(l, id, key)?.id;

  it("follow a link, or go to the nearest when there is none", () => {
    expect(go("a", "ArrowRight")).toBe("x");
    expect(go("z", "ArrowLeft")).toBe("x");
    expect(go("y", "ArrowRight")).toBe("z");
    expect(go("a", "ArrowDown")).toBe("b");
    expect(go("a", "ArrowLeft")).toBeUndefined();
    expect([go("y", "Home"), go("a", "End")]).toEqual(["a", "z"]);
  });

  it("reach every box from the first", () => {
    const facts = layOut({ nodes: many, edges: Array.from({ length: 200 }, (_, i) => edge(`n${i}`, `n${i + 1}`)) }, new Set(foldable(many)));
    const seen = new Set(["n0"]);
    const queue = ["n0"];
    while (queue.length > 0) {
      const id = queue.pop()!;
      for (const key of ["ArrowDown", "ArrowUp", "ArrowRight", "ArrowLeft", "Home", "End"]) {
        const next = neighbor(facts, id, key)?.id;
        if (next && !seen.has(next)) {
          seen.add(next);
          queue.push(next);
        }
      }
    }
    expect(seen.size).toBe(300);
  });
});

describe("finding", () => {
  const nodes = [node("a", 0, { name: "Weekly sales" }), node("b", 0, { name: "sales", kind: "Asset", status: { word: "Failed" } }), node("c", 0, { change: { mark: "gone" } })];

  it("looks at names, kinds, statuses and changes", () => {
    expect(findNodes(nodes, "SALES").map((n) => n.id)).toEqual(["a", "b"]);
    expect(findNodes(nodes, "sales failed").map((n) => n.id)).toEqual(["b"]);
    expect(findNodes(nodes, "removed").map((n) => n.id)).toEqual(["c"]);
    expect(findNodes(nodes, "  ")).toEqual([]);
  });

  it("marks what was found, also when it is not a plain word", () => {
    expect(pieces("orders (old)", "(old)")).toEqual([{ text: "orders ", found: false }, { text: "(old)", found: true }]);
    expect(pieces("orders", "")).toEqual([{ text: "orders", found: false }]);
  });
});
