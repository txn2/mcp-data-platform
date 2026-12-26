import { describe, expect, it } from "vitest";
import type { FlowStructure } from "./graph";
import { sampleGraph } from "./testGraph";
import {
  COLLAPSE_AT,
  boxText,
  defaultFolded,
  fold,
  nodeText,
  nodesIn,
  stepCard,
} from "./structureModel";

// big is a structure whose helper holds more nodes than open folded.
function big(): FlowStructure {
  const s = sampleGraph().structure;
  const extra = Array.from({ length: COLLAPSE_AT }, (_, i) => ({
    id: `x:${i}`,
    kind: "step" as const,
    step: "op:1",
    box: "b:1",
    line: 5,
  }));
  return { ...s, nodes: [...s.nodes, ...extra] };
}

describe("structureModel", () => {
  it("counts the nodes a box holds, nested boxes included", () => {
    const s = sampleGraph().structure;
    expect(nodesIn(s, "b:1")).toBe(1);
    const nested = { ...s, boxes: [...s.boxes, { id: "b:3", kind: "loop" as const, label: "for x in y", parent: "b:1", line: 5 }] };
    nested.nodes = [...nested.nodes, { id: "s:9", kind: "step", step: "op:1", box: "b:3", line: 5 }];
    expect(nodesIn(nested, "b:1")).toBe(2);
  });

  it("opens a large helper folded", () => {
    expect(defaultFolded(sampleGraph().structure)).toEqual(new Set());
    expect(defaultFolded(big())).toEqual(new Set(["b:1"]));
  });

  it("draws a folded helper as one node carrying its edges", () => {
    const s = sampleGraph().structure;
    const v = fold(s, new Set(["b:1"]));
    expect(v.nodes.find((n) => n.id === "s:2")).toBeUndefined();
    const f = v.nodes.find((n) => n.id === "b:1")!;
    expect(f.kind).toBe("fn");
    expect(v.boxes.map((b) => b.id)).toEqual(["b:2"]);
    expect(v.edges).toContainEqual({ from: "s:1", to: "b:1" });
    expect(v.edges).toContainEqual({ from: "b:1", to: "s:3" });
    expect(fold(s, new Set())).toEqual({ nodes: s.nodes, edges: s.edges, boxes: s.boxes });
  });

  it("drops the edges inside a folded box and keeps one of each left", () => {
    const s = big();
    s.edges = [...s.edges, { from: "s:2", to: "x:0" }, { from: "x:0", to: "s:3" }];
    const v = fold(s, new Set(["b:1"]));
    expect(v.edges.filter((e) => e.from === "b:1" && e.to === "s:3")).toHaveLength(1);
    expect(v.edges.some((e) => e.from === e.to)).toBe(false);
  });

  it("words each node as agreed", () => {
    const g = sampleGraph();
    const text = (id: string) => nodeText(g.structure.nodes.find((n) => n.id === id)!, g);
    expect(text("s:1")).toBe("Start");
    expect(text("s:8")).toBe("End");
    expect(text("s:6")).toBe("Stops: unknown mode");
    expect(text("s:4")).toBe('If mode == "full"');
    expect(text("s:2")).toBe("Query trino");
    expect(nodeText({ id: "r", kind: "return", line: 3 })).toBe("Returns early");
    expect(nodeText({ id: "s", kind: "stop", line: 3 })).toBe("Stops");
    expect(nodeText({ id: "p", kind: "step", step: "op:99", label: "platform.query", line: 3 }, g)).toBe("platform.query");
    expect(nodeText({ id: "p", kind: "step", line: 3 })).toBe("platform call");
    expect(stepCard({ id: "s:1", kind: "start", line: 0 }, g)).toBeUndefined();
    expect(boxText(g.structure.boxes[1]!)).toBe("Repeats: for d in days");
    expect(boxText(g.structure.boxes[0]!)).toBe("load(day)");
  });

  it("names the start of each entry (#3243)", () => {
    expect(nodeText({ id: "s:4", kind: "start", label: "handle(req)", line: 0 })).toBe("Start: handle(req)");
    expect(nodeText({ id: "s:9", kind: "start", line: 0 })).toBe("Start");
  });
});
