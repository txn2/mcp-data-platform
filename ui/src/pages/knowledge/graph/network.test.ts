import { describe, expect, it } from "vitest";

import type { HowLinked, WebAnswer } from "@/api/portal/hooks/knowledgeWeb";
import { sampleNetwork } from "@/mocks/data/knowledgeSample";
import { graphPath, readView, viewPath } from "./address";
import { fitted, zoomAt } from "./camera";
import { linkWords, markOf } from "./kinds";
import { layOut } from "./layout";
import { besideTopic, connect, countKinds, networkOf, reach, topicsIn } from "./network";
import { aroundPlaces, networkPlaces, typePlaces } from "./places";
import { LOOSE, topicsOf, type Pair } from "./topics";

const NONE = new Set<string>();

/** "p:Returns" is a page of that name. */
const KINDS: Record<string, string> = { p: "knowledge_page", t: "dataset", s: "script", a: "asset" };
const net = (items: string[], links: [from: string, to: string, how?: HowLinked][]) => {
  const refOf = (item: string) => `mcp:${KINDS[item[0]!]}:${item.slice(2)}`;
  const answer: WebAnswer = {
    nodes: items.map((i) => ({ ref: refOf(i), kind: KINDS[i[0]!]!, name: i.slice(2) })),
    edges: links.map(([from, to, how = "text"]) => ({ from: refOf(from), to: refOf(to), how: [how] })),
    cut: false,
  };
  const made = networkOf(answer);
  return { made, at: (item: string) => made.at.get(refOf(item))! };
};

describe("the address of a view", () => {
  it("leaves out what is as usual, and reads back what it wrote", () => {
    expect(viewPath({})).toBe("/knowledge/graph");
    expect(graphPath("mcp:asset:a")).toBe("/knowledge/graph?item=mcp%3Aasset%3Aa&around=mcp%3Aasset%3Aa");
    const view = { view: "type" as const, item: "z", topic: "w", around: "x", steps: 3, connect: true, from: "x", to: "y", check: "deleted" as const, off: ["asset", "tag"] };
    expect(readView(viewPath(view))).toEqual(view);
  });

  it("falls back where the address says something unknown", () => {
    expect(readView("/knowledge/graph?view=spiral&steps=9&check=few")).toEqual(readView("/knowledge/graph"));
  });
});

describe("the topics", () => {
  const ring = (from: number): Pair[] => [[from, from + 1], [from + 1, from + 2], [from + 2, from + 3], [from + 3, from], [from, from + 2]];

  it("are the groups that link mostly to each other", () => {
    const { of, count, small } = topicsOf(9, [...ring(0), ...ring(4), [3, 4]]);
    expect(new Set(of.slice(0, 4)).size).toBe(1);
    expect(new Set(of.slice(4, 8)).size).toBe(1);
    expect(of[0]).not.toBe(of[4]);
    expect(of[8]).toBe(LOOSE);
    expect([count, small]).toEqual([2, false]);
  });

  it("put pairs that are linked with nothing else together, last, in a large network", () => {
    const chain = (from: number, items: number): Pair[] => Array.from({ length: items - 1 }, (_, i) => [from, from + i + 1] as const);
    const { of, count, small } = topicsOf(54, [...chain(0, 30), ...chain(30, 20), [50, 51], [52, 53]]);
    expect(small).toBe(true);
    expect(count).toBe(3);
    expect(of.slice(50)).toEqual([2, 2, 2, 2]);
  });

  it("have no topic where nothing is linked", () => {
    expect(topicsOf(0, []).count).toBe(0);
    expect(topicsOf(3, []).of).toEqual([LOOSE, LOOSE, LOOSE]);
  });

  it("are named after the most linked item, and rather after a page than a table", () => {
    const one = (...links: Parameters<typeof net>[1]) => {
      const { made } = net(["t:sales.receipts", "p:Daily sales", "a:One", "a:Two", "a:Three"], links);
      return topicsIn(made, { of: made.items.map(() => 0), count: 1, small: false, x: new Float32Array(5), y: new Float32Array(5) }).map((t) => t.name);
    };
    const read: Parameters<typeof net>[1] = [["a:One", "t:sales.receipts"], ["a:Two", "t:sales.receipts"], ["a:Three", "t:sales.receipts"], ["p:Daily sales", "t:sales.receipts"]];
    expect(one(...read)).toEqual(["sales.receipts"]);
    expect(one(...read, ["p:Daily sales", "a:One"])).toEqual(["Daily sales"]);
  });
});

describe("the layout", () => {
  const sample = networkOf({ ...sampleNetwork(200, 500), cut: false });
  const layout = layOut(sample.items.length, sample.pairs);

  it("is the same each time, in whatever order the server answers", () => {
    const again = networkOf({ ...sampleNetwork(200, 500), cut: false });
    const { nodes, edges } = sampleNetwork(200, 500);
    const turned = networkOf({ nodes: [...nodes].reverse(), edges, cut: false });
    expect(layOut(again.items.length, again.pairs)).toEqual(layout);
    expect(layOut(turned.items.length, turned.pairs)).toEqual(layout);
  });

  it("gives every item a place of its own, and puts those without links below", () => {
    const spots = new Set(sample.items.map((_, i) => `${layout.x[i]!.toFixed(2)},${layout.y[i]!.toFixed(2)}`));
    expect(spots.size).toBe(sample.items.length);
    const [loose, linked] = [true, false].map((l) => sample.items.flatMap((_, i) => ((layout.of[i] === LOOSE) === l ? [layout.y[i]!] : [])));
    expect(loose!.length).toBeGreaterThan(0);
    expect(Math.min(...loose!)).toBeGreaterThan(Math.max(...linked!));
  });

  it("gives by type one column to each type and one row to each topic", () => {
    const topics = topicsIn(sample, layout);
    const { grid, x, on } = typePlaces(sample, topics, NONE, { width: 1000, height: 600 });
    expect(grid!.rows).toHaveLength(topics.length);
    expect(grid!.columns.slice(0, 3)).toEqual(["resource", "dataset", "script"]);
    const middle = (kind: string) => {
      const xs = sample.items.flatMap((n, i) => (n.kind === kind && on[i] ? [x[i]!] : []));
      return xs.reduce((a, b) => a + b, 0) / xs.length;
    };
    expect(middle("dataset")).toBeLessThan(middle("script"));
    expect(middle("script")).toBeLessThan(middle("asset"));
    const without = typePlaces(sample, topics, new Set(["dataset"]), { width: 1000, height: 600 });
    expect(without.grid!.columns).not.toContain("dataset");
    expect(sample.items.some((n, i) => n.kind === "dataset" && without.on[i])).toBe(false);
  });
});

describe("the ways through the network", () => {
  const { made, at } = net(["p:A", "t:B", "s:C", "a:D", "p:E"], [["p:A", "t:B"], ["s:C", "t:B", "reads"], ["s:C", "a:D", "makes"]]);

  it("counts links, whatever their direction, and puts the most linked first", () => {
    expect(made.items[at("t:B")]!.links).toBe(2);
    expect(made.items[at("p:E")]!.links).toBe(0);
    expect(made.byLinks.slice(0, 2).map((i) => made.items[i]!.name)).toEqual(["B", "C"]);
  });

  it("reaches items step by step, and not through a hidden type", () => {
    expect(reach(made, at("p:A"), 2, NONE).list.map((i) => made.items[i]!.name)).toEqual(["A", "B", "C"]);
    expect(reach(made, at("p:A"), 3, new Set(["script"])).list).toHaveLength(2);
    const { on } = aroundPlaces(made, at("p:A"), 1, NONE);
    expect([...on].reduce((a, b) => a + b, 0)).toBe(2);
  });

  it("finds a shortest connection, or says that there is none", () => {
    expect(connect(made, at("p:A"), at("a:D"))!.items.map((i) => made.items[i]!.name)).toEqual(["A", "B", "C", "D"]);
    expect(connect(made, at("p:A"), at("a:D"))!.links).toHaveLength(3);
    expect(connect(made, at("p:A"), at("p:E"))).toBeNull();
  });

  it("leaves out a link to an item that is not there, and names what has lost its name", () => {
    const odd = networkOf({ nodes: [{ ref: "mcp:script:x", kind: "script", name: "", state: "deleted" }], edges: [{ from: "mcp:script:x", to: "mcp:asset:y", how: ["makes"] }], cut: false });
    expect(odd.links).toHaveLength(0);
    expect(odd.items[0]!.name).toBe("Deleted automation");
  });

  it("counts the links between topics, and the items of each type", () => {
    const of = made.items.map(({ name }) => ["AB", "C", "DE"].findIndex((t) => t.includes(name)));
    expect(besideTopic(made, of, 1)).toEqual([[0, 1], [2, 1]]);
    expect(countKinds(made.items)).toEqual([{ kind: "knowledge_page", count: 2 }, { kind: "dataset", count: 1 }, { kind: "script", count: 1 }, { kind: "asset", count: 1 }]);
  });
});

describe("the camera", () => {
  const { made } = net(["p:A", "t:B"], [["p:A", "t:B"]]);
  const places = networkPlaces(made, layOut(2, made.pairs), NONE);

  it("fits what is asked into the drawing, and does not blow up a few items", () => {
    const { x, y, k } = fitted(places, [0, 1], { width: 800, height: 600 }, "network");
    expect(k).toBeLessThanOrEqual(2.2);
    for (const i of [0, 1]) {
      expect(places.x[i]! * k + x).toBeGreaterThan(0);
      expect(places.x[i]! * k + x).toBeLessThan(800);
      expect(places.y[i]! * k + y).toBeGreaterThan(0);
      expect(places.y[i]! * k + y).toBeLessThan(600);
    }
    expect(fitted(places, [], { width: 800, height: 600 }, "network").k).toBe(1);
  });

  it("zooms around the pointer, within limits", () => {
    const next = zoomAt({ x: 10, y: 20, k: 1 }, 2, [100, 100]);
    expect(next).toEqual({ x: -80, y: -60, k: 2 });
    expect(zoomAt(next, 1000, [0, 0]).k).toBe(8);
  });
});

describe("the words and signs", () => {
  it("says a link once, however often it was made", () => {
    expect(linkWords(["text", "hand"]).map((w) => w.list)).toEqual([["Mentions", "Mentioned in"]]);
    expect(linkWords(["reads", "makes"]).map((w) => w.say[1])).toEqual(["is read by", "is created by"]);
  });

  it("gives every type a sign that no other has", () => {
    const kinds = ["knowledge_page", "glossary_term", "glossary_node", "tag", "domain", "data_product", "dataset", "resource", "column", "connection", "schema_document", "script", "prompt", "asset", "collection", "something new"];
    expect(new Set(kinds.map((k) => JSON.stringify(markOf(k)))).size).toBe(kinds.length);
  });
});
