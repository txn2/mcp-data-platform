import { afterEach, beforeEach, describe, expect, it } from "vitest";

import type { AppDiagram, AppLink, AppNode } from "@/api/applications/parts";
import { condensed, flowOf, MANY, nodePath, relatedTo, sayDifferent, standsFor, type AppFlow } from "./items";
import { layOut, pathOf } from "./layOut";

const node = (id: string, kind: AppNode["kind"], more: Partial<AppNode> = {}): AppNode => ({ id, kind, label: id, ...more }) as AppNode;
const link = (from: string, kind: string, to: string) => ({ from, to, kind }) as AppLink;
const diagram = (nodes: AppNode[], links: AppLink[] = [], more: Partial<AppDiagram> = {}): AppDiagram => ({ nodes, links, findings: [], ...more }) as AppDiagram;
const finding = (at: string, message: string) => ({ findings: [{ kind: "unwritten_table", node: at, message, blocks: false }] }) as Partial<AppDiagram>;
const ends = (f: AppFlow) => f.wires.map((w) => `${w.from}${w.both ? "<>" : ">"}${w.to}`).sort();

// A schedule names its time zone only to a reader in another one.
const zone = process.env.TZ;

describe("the flow of an application", () => {
  beforeEach(() => { process.env.TZ = "America/New_York"; });
  afterEach(() => {
    if (zone === undefined) delete process.env.TZ;
    else process.env.TZ = zone;
  });

  it("goes the way the data goes, not from the part that acts", () => {
    const f = flowOf(diagram([node("s", "script"), node("in", "table"), node("out", "table"), node("web", "site"), node("lib", "library"), node("ops", "channel")], [
      link("s", "reads", "in"), link("s", "writes", "out"), link("web", "calls", "s"), link("s", "loads", "lib"), link("s", "notifies", "ops"),
    ]), []);
    expect(ends(f)).toEqual(["in>s", "lib>s", "s>ops", "s>out", "s>web"]);
  });

  it("draws what is read and written as one line with two ends, the table first", () => {
    const nodes = [node("s", "script"), node("t", "table")];
    expect(ends(flowOf(diagram(nodes, [link("s", "reads", "t"), link("s", "writes", "t")]), []))).toEqual(["t<>s"]);
    expect(ends(flowOf(diagram(nodes, [link("s", "writes", "t"), link("s", "reads", "t")]), []))).toEqual(["t<>s"]);
  });

  it("says what starts an automation, and what a part is", () => {
    const f = flowOf(diagram([
      node("a", "script", { detail: ["schedule 0 7 * * * UTC", "endpoint /endpoints/x"], part_id: "a" }), node("b", "script"), node("c", "script"),
      node("hook", "source"), node("t", "table", { detail: ["connection acme"] }), node("f", "output", { computed: true }), node("q", "message_queue" as never),
    ], [link("hook", "event", "c")]), [{ id: "a", description: "Sums up the sales" }]);
    expect(f.items.map((i) => i.under)).toEqual(["Every day at 7:00 AM, UTC, and 1 other way", "Manually", "When an event arrives", "Webhook source", "Table in acme", "File", "Message queue"]);
    expect(f.items[0]!.does).toBe("Sums up the sales");
    expect(f.items[5]!.name).toBe("A file chosen when it runs");
  });

  it("draws the schema only where it has no tables, or a problem of its own", () => {
    const names = (d: AppDiagram) => flowOf(d, []).items.map((i) => i.id);
    expect(names(diagram([node("db", "schema")]))).toEqual(["db"]);
    expect(names(diagram([node("db", "schema"), node("t", "table")]))).toEqual(["t"]);
    expect(names(diagram([node("db", "schema"), node("t", "table")], [], finding("db", "no role")))).toEqual(["db", "t"]);
  });

  it("marks a problem and a change", () => {
    const f = flowOf(diagram([node("t", "table"), node("s", "script", { change: "changed", was_version: 2, version: 3 }), node("n", "script", { change: "added" })], [], finding("t", "nothing writes it")), []);
    expect(f.items[0]!.problem).toEqual({ word: "No source", text: "Nothing writes it." });
    expect(f.items[1]).toMatchObject({ mark: "Changed", versions: "Version 2 to 3" });
    expect(f.items[2]!.mark).toBe("New");
  });

  it("names what an item is linked to", () => {
    const f = flowOf(diagram([node("s", "script"), node("a", "table"), node("b", "table")], [link("s", "writes", "b"), link("s", "reads", "a")]), []);
    const said = (id: string) => relatedTo(f, [id]).map((r) => `${r.title}: ${r.items.map((i) => i.name).join(", ")}`);
    expect(said("s")).toEqual(["Reads: a", "Writes: b"]);
    expect(said("b")).toEqual(["Filled by: s"]);
  });
});

/** `n` automations that each fill a table of their own, from one that all read, and a chain of three. */
const large = (n: number): AppDiagram => diagram(
  [node("shared", "table"), ...Array.from({ length: n }, (_, i) => [node(`s${i}`, "script"), node(`t${i}`, "table")]).flat(), node("last", "script")],
  [...Array.from({ length: n }, (_, i) => [link(`s${i}`, "reads", "shared"), link(`s${i}`, "writes", `t${i}`)]).flat(), link("last", "reads", "t0")],
);

describe("a large application", () => {
  const all = flowOf(large(MANY / 2), []);

  it("puts a table on the one automation that uses it, and draws those that are alike as one", () => {
    const f = condensed(all, () => true);
    expect(f.items.map((i) => i.name)).toEqual(["shared", "s0", "t0", "s1 and 13 more", "last"]);
    expect(ends(f)).toEqual(["group:s1>last", "s0>t0", "shared>group:s1", "shared>s0", "t0>last"].filter((w) => w !== "group:s1>last"));
    expect(standsFor(f, "t5")).toBe("group:s1");
    expect(standsFor(f, "s5")).toBe("group:s1");
  });

  it("draws a table on the automation that fills it where the width is not enough", () => {
    const f = condensed(all, () => false);
    expect(ends(f)).toContain("s0>last");
    expect(f.items.find((i) => i.id === "s0")!.writes).toBe("Writes t0");
  });

  it("leaves a small one, and an item with a problem, as they are", () => {
    const small = flowOf(large(3), []);
    expect(condensed(small, () => false)).toBe(small);
    const f = condensed(flowOf({ ...large(MANY / 2), ...finding("t5", "nothing reads it") } as AppDiagram, []), () => true);
    expect(f.items.map((i) => i.id)).toContain("t5");
  });
});

describe("the place of each item", () => {
  const flow = (...pairs: [string, string][]) => ({ items: [...new Set(pairs.flat())].map((id) => ({ id }) as AppFlow["items"][number]), wires: pairs.map(([from, to]) => ({ from, to, both: false, removed: false })) });
  const xs = (placed: ReturnType<typeof layOut>) => Object.fromEntries([...placed.at].map(([id, { x }]) => [id, x]));

  it("stands in columns from left to right", () => {
    const x = xs(layOut(flow(["a", "b"], ["b", "c"], ["late", "c"]), 1200));
    expect(x.a).toBeLessThan(x.b!);
    expect(x.b).toBeLessThan(x.c!);
    // What only the last one reads stands right before it, not at the far left.
    expect(x.late).toBe(x.b);
  });

  it("does not need more columns for items that lead to each other", () => {
    const x = xs(layOut(flow(["in", "a"], ["a", "b"], ["b", "a"]), 1200));
    expect(new Set(Object.values(x)).size).toBe(3);
    expect(x.a).toBeLessThan(x.b!);
  });

  it("gets narrower to fit the width", () => {
    const chain = flow(["a", "b"], ["b", "c"], ["c", "d"], ["d", "e"], ["e", "f"]);
    for (const room of [1700, 1300, 1100, 950]) expect(layOut(chain, room).width).toBeLessThanOrEqual(room);
  });

  it("puts what has no link below, inside the width", () => {
    const f = flow(["a", "b"]);
    const placed = layOut({ ...f, items: [...f.items, ...["x", "y", "z"].map((id) => ({ id }) as AppFlow["items"][number])] }, 500);
    expect(placed.at.get("x")!.y).toBeGreaterThan(placed.at.get("a")!.y);
    expect(placed.at.get("z")!.y).toBeGreaterThan(placed.at.get("x")!.y);
    expect(placed.width).toBeLessThanOrEqual(500);
  });

  it("leads a line around where it goes back", () => {
    const placed = layOut(flow(["a", "b"], ["b", "a"]), 1200);
    expect(pathOf({ from: "a", to: "b" }, placed)).not.toContain("V");
    expect(pathOf({ from: "b", to: "a" }, placed)).toContain("V");
  });
});

it("counts what is different from another release", () => {
  const changes = (...all: AppNode["change"][]) => diagram(all.map((change, i) => node(`${i}`, "script", { change })), [], { compared_with: 14 as never });
  expect(sayDifferent(changes("added", "changed", "changed", "unchanged"))).toBe("3 items are different from release 14: 1 new, 2 changed.");
  expect(sayDifferent(changes("removed"))).toBe("1 item is different from release 14: 1 removed.");
  expect(sayDifferent(changes("unchanged"))).toBe("Nothing changed since release 14.");
});

it("opens what the reader can open", () => {
  const d = diagram([node("script:s 1", "script"), node("site:web", "site", { label: "web" }), node("source:hooks", "source"), node("script:gone", "script", { change: "removed" })]);
  expect(nodePath("script:s 1", d, false)).toBe("/automations/s%201");
  expect(nodePath("site:web", d, false)).toBe("/sites/web");
  expect(nodePath("source:hooks", d, false)).toBe("");
  expect(nodePath("source:hooks", d, true)).toBe("/admin/webhooks/hooks");
  expect(nodePath("script:gone", d, true)).toBe("");
});
