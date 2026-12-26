import { describe, expect, it } from "vitest";

import type { AppDiagram, AppNode } from "@/api/applications/parts";
import { factsOf, nodePath, sayDifferent } from "./appFacts";

const node = (id: string, kind: AppNode["kind"], more: Partial<AppNode> = {}): AppNode => ({ id, kind, label: id, ...more }) as AppNode;
const diagram = (nodes: AppNode[], more: Partial<AppDiagram> = {}): AppDiagram => ({ nodes, links: [], findings: [], ...more }) as AppDiagram;

describe("the drawing of an application", () => {
  it("joins two links between the same two", () => {
    const { edges } = factsOf(diagram([node("s", "script"), node("t", "table")], { links: [{ from: "s", to: "t", kind: "reads" }, { from: "s", to: "t", kind: "writes" }, { from: "e", to: "s", kind: "event" }] } as never));
    expect(edges).toEqual([{ from: "s", to: "t", why: "reads and writes", starts: false }, { from: "e", to: "s", why: "starts", starts: true }]);
  });

  it("draws the schema only where it has no tables, or a problem of its own", () => {
    const names = (d: AppDiagram) => factsOf(d).nodes.map((n) => n.id);
    expect(names(diagram([node("db", "schema")]))).toEqual(["db"]);
    expect(names(diagram([node("db", "schema"), node("t", "table")]))).toEqual(["t"]);
    expect(names(diagram([node("db", "schema"), node("t", "table")], { findings: [{ kind: "x", node: "db", message: "no role", blocks: true }] } as never))).toEqual(["db", "t"]);
  });

  it("says a problem, a change and a name that is not known yet", () => {
    const { nodes } = factsOf(diagram([node("s", "script", { change: "changed", was_version: 2, version: 3 }), node("t", "table", { computed: true })], { findings: [{ kind: "x", node: "s", message: "it reads a table", blocks: false }] } as never));
    expect(nodes[0]).toMatchObject({ status: { word: "Warning", why: "It reads a table." }, change: { mark: "changed", note: "version 2 to 3" } });
    expect(nodes[1]!.name).toBe("A table chosen when it runs");
  });

  it("draws a kind of part and of link that this page does not know", () => {
    const { nodes, edges } = factsOf(diagram([node("s", "script"), node("q", "message_queue" as never)], { links: [{ from: "s", to: "q", kind: "enqueues" }] } as never));
    expect(nodes[1]).toMatchObject({ kind: "Message queue", column: 2 });
    expect(edges[0]!.why).toBe("uses");
  });
});

it("counts what is different from another release", () => {
  const changes = (...all: AppNode["change"][]) => diagram(all.map((change, i) => node(`${i}`, "script", { change })), { compared_with: 14 } as never);
  expect(sayDifferent(changes("added", "changed", "changed", "unchanged"))).toBe("3 items are different from release 14: 1 new, 2 changed.");
  expect(sayDifferent(changes("removed"))).toBe("1 item is different from release 14: 1 removed.");
  expect(sayDifferent(changes("unchanged"))).toBe("Nothing is different.");
});

it("opens what the reader can open", () => {
  const d = diagram([node("script:s 1", "script"), node("site:web/prod", "site", { label: "web" }), node("source:hooks", "source"), node("script:gone", "script", { change: "removed" })]);
  expect(nodePath("script:s 1", d, false)).toBe("/automations/s%201");
  expect(nodePath("site:web/prod", d, false)).toBe("/sites/web");
  expect(nodePath("source:hooks", d, false)).toBe("");
  expect(nodePath("source:hooks", d, true)).toBe("/admin/webhooks/hooks");
  expect(nodePath("script:gone", d, true)).toBe("");
});
