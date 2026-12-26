import { describe, expect, it } from "vitest";

import type { FlowGraph, FlowStep } from "@/api/automations/flow";
import { sourceOf } from "@/mocks/data/automations/code";
import { graphOf } from "@/mocks/data/automations/graph";
import { findAutomation } from "@/mocks/data/automations/store";
import { isIn, linesOf, sayLoop, stagesOf, type Line, type StepLine } from "./lines";
import { treeOf } from "./tree";

const read = (main: string, more = "") => {
  const { step_names, ...graph } = graphOf(`${more}def main():\n${main}`);
  return linesOf(treeOf(graph), graph, step_names);
};
const ofMock = (id: string) => {
  const { step_names, ...graph } = graphOf(sourceOf(findAutomation(id)!));
  return linesOf(treeOf(graph), graph, step_names);
};
const said = (lines: Line[]) => lines.map((l) => l.says);
const names = (things: { name: string }[]) => things.map((t) => t.name);
const FILE = 'platform.export(name="a", format="csv")';
const TELL = 'platform.notify(channel="team")';

/** One step as the server gives it. */
function step(node: Partial<FlowStep>, names_: Record<string, { name: string; connection?: string; on?: string }> = {}, edges: FlowGraph["edges"] = []): StepLine {
  const nodes: FlowStep[] = [{ id: "op:0", role: "input", kind: "state", title: "Last run's state", line: 1 }, { id: "op:1", role: "reads", kind: "query", title: "Query", line: 2, ...node }];
  const graph = { nodes, edges, structure: { nodes: [{ id: "s:1", kind: "start" }, { id: "s:2", kind: "step", step: "op:1" }, { id: "s:3", kind: "end" }], edges: [] } };
  return linesOf(treeOf(graph), graph, names_)[0] as StepLine;
}

describe("what a step says", () => {
  it("is what its author wrote above the call, else what the call does", () => {
    expect(said(read(`    # One row for each store.\n    ${FILE}\n    ${TELL}\n`))).toEqual(["One row for each store", "Sends a message to team"]);
  });

  it("names when it is done and how often, in words", () => {
    const [first, second] = read(`    # Only when there are orders\n    if rows:\n        ${TELL}\n    for order in orders:\n        ${FILE}\n`) as StepLine[];
    expect(first!.when).toEqual(["Only when there are orders"]);
    expect(second!.loops).toEqual(["Once for each order"]);
  });

  it("does not show a condition as code", () => {
    const [only] = read(`    if len(rows) > 3:\n        ${TELL}\n`) as StepLine[];
    expect(only!.when).toEqual(["Only in some cases"]);
  });

  it("shows both ways of a choice", () => {
    expect(said(read(`    if a:\n        ${TELL}\n    else:\n        ${FILE}\n`))).toEqual(["In some cases", "Sends a message to team", "Otherwise", "Saves the file a"]);
  });

  it("says the message with which it stops", () => {
    expect(said(read('    if not rows:\n        fail("There are no sales yet")\n    platform.notify(channel="team")\n'))[0]).toBe("Stops with the error “There are no sales yet”");
  });
});

describe("sayLoop", () => {
  it.each([
    [{ caption: "Every store.", text: "for s in stores" }, "Every store"],
    [{ caption: "", text: "for store_name in stores" }, "Once for each store name"],
    [{ caption: "", text: "for r in rows" }, "Repeated"],
    [{ caption: "", text: "for a, b in pairs" }, "Repeated"],
  ])("%o", (loop, text) => expect(sayLoop(loop)).toBe(text));
});

describe("what it reads and writes", () => {
  it("names tables, and the connection where the table is not known", () => {
    expect(step({ kind: "query", detail: ["read orders", "read stores"] }, { "op:1": { name: "Reads orders", connection: "warehouse" } }).reads).toMatchObject([{ name: "orders", note: "Table in warehouse" }, { name: "stores" }]);
    expect(names(step({ kind: "query", detail: ["statement built at run time"] }, { "op:1": { name: "Reads", connection: "warehouse" } }).reads)).toEqual(["warehouse"]);
  });

  it("puts what a transaction reads and what it changes on their own sides", () => {
    const both = step({ kind: "transaction", role: "writes", detail: ["read prices", "update orders", "insert into order_lines"] }, { "op:1": { name: "Changes data", connection: "shop" } });
    expect([names(both.reads), names(both.writes)]).toEqual([["prices"], ["orders", "order_lines"]]);
  });

  it("shows no code in a name", () => {
    expect(names(step({ kind: "export", role: "output", subtitle: "sales-{day}.csv" }).writes)).toEqual(["sales-….csv"]);
    expect(names(step({ kind: "notify", role: "writes", title: "Notify {channel}" }).writes)).toEqual(["A message"]);
  });

  it("gives what the last run saved to the step that uses it", () => {
    expect(names(step({}, {}, [{ from: "op:0", to: "op:1" }]).reads)).toContain("Values of the last run");
    expect(names(step({}).reads)).not.toContain("Values of the last run");
  });
});

describe("a long automation", () => {
  const lines = ofMock("au-stock");

  it("is shown in stages, each with what its steps read and write", () => {
    const [check, copy] = stagesOf(lines);
    expect(check).toMatchObject({ says: "Checks that the files of the day are complete", first: 1, last: 2 });
    expect(names(copy!.reads)).toEqual(["stock_levels", "supplier_prices"]);
    expect(names(copy!.writes)).toEqual(["till_stock", "till_prices"]);
    expect(isIn(copy!, copy!.lines[0]!.id)).toBe(true);
    expect(isIn(check!, copy!.lines[0]!.id)).toBe(false);
  });

  it("keeps a short one as it is", () => {
    expect(stagesOf(ofMock("au-region"))).toEqual([]);
  });
});
