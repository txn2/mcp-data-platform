import { describe, expect, it } from "vitest";

import { findAutomation } from "@/mocks/data/automations/store";
import { sourceOf } from "@/mocks/data/automations/code";
import { graphOf } from "@/mocks/data/automations/graph";
import { closedAtFirst, flat, stepsIn, treeOf, type Item } from "./tree";

const read = (main: string, more = "") => treeOf(graphOf(`${more}def main():\n${main}`));
const words = (items: Item[]): unknown[] => items.map((x) => {
  if (x.kind === "if") return { if: x.text, yes: words(x.yes), no: words(x.no) };
  if ("items" in x) return { [x.kind]: x.text, items: words(x.items) };
  return x.kind === "step" ? x.step.kind : x.kind;
});
const NOTE = 'platform.notify(channel="a")';
const FILE = 'platform.export(name="a", format="csv")';

describe("treeOf", () => {
  it("goes on after a question whose answer ends the run", () => {
    expect(words(read(`    if not rows:\n        fail("none")\n    ${FILE}\n`))).toEqual([{ if: "not rows", yes: ["stop"], no: [] }, "export"]);
  });

  it("keeps apart what is done for each answer, and joins them again", () => {
    expect(words(read(`    if a:\n        ${NOTE}\n    else:\n        ${FILE}\n    platform.save_state(1)\n`))).toEqual([{ if: "a", yes: ["notify"], no: ["export"] }, "save_state"]);
  });

  it("goes on when only one answer does something", () => {
    expect(words(read(`    if a:\n        ${NOTE}\n    ${FILE}\n`))).toEqual([{ if: "a", yes: ["notify"], no: [] }, "export"]);
  });

  it("says what leaves a repetition", () => {
    expect(words(read(`    for x in y:\n        if done:\n            break\n        ${NOTE}\n    ${FILE}\n`))).toEqual([{ loop: "for x in y", items: [{ if: "done", yes: ["leave"], no: [] }, "notify"] }, "export"]);
  });

  it("puts the steps of a function in it, each time it is called", () => {
    const tree = read("    tell()\n    tell()\n", `def tell():\n    """Tells it."""\n    ${NOTE}\n\n\n`);
    expect(words(tree)).toEqual([{ function: "tell()", items: ["notify"] }, { function: "tell()", items: ["notify"] }]);
    expect(stepsIn(tree).map((s) => s.no)).toEqual([1, 2]);
  });

  it("numbers the steps of real code from first to last", () => {
    const { nodes, structure } = graphOf(sourceOf(findAutomation("au-region")!));
    const steps = stepsIn(treeOf({ nodes, structure }));
    expect(steps.map((s) => s.no)).toEqual(steps.map((_, i) => i + 1));
    expect(steps).toHaveLength(nodes.length);
    expect(steps[0]!.step.kind).toBe("state");
  });

  it("shows each way in which it can be started", () => {
    const step = (id: string) => ({ id, role: "writes", kind: "notify", title: id, line: 1 });
    const tree = treeOf({
      nodes: [step("op:1"), step("op:2")],
      structure: {
        nodes: [{ id: "s:1", kind: "start", label: "handle(req)" }, { id: "s:2", kind: "step", step: "op:1" }, { id: "s:3", kind: "end" }, { id: "s:4", kind: "start", label: "main()" }, { id: "s:5", kind: "step", step: "op:2" }, { id: "s:6", kind: "end" }],
        edges: [],
      },
    });
    expect(words(tree)).toEqual([{ start: "handle(req)", items: ["notify"] }, { start: "main()", items: ["notify"] }]);
  });

  it("has no steps for code that cannot be read", () => {
    expect(treeOf(graphOf("def main():\n    while True:\n        pass\n"))).toEqual([]);
  });
});

describe("closedAtFirst", () => {
  const big = read("    tell()\n", `def tell():\n${`    ${NOTE}\n`.repeat(9)}\n\n`);

  it("closes a function of many steps", () => {
    expect([...closedAtFirst(big)]).toEqual([big[0]!.id]);
  });

  it("leaves it open around the step where the run failed", () => {
    expect(closedAtFirst(big, stepsIn(big)[3]!.id).size).toBe(0);
    expect(flat(big)).toHaveLength(10);
  });
});
