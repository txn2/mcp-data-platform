import { readFileSync } from "node:fs";
import path from "node:path";
import { expect, it } from "vitest";

import { findRows, type Findable } from "./listSearch";

interface Thing { name: string; note: string; owner: string; person: string }

// The cases of the server's own test.
const { things, searches } = JSON.parse(readFileSync(path.resolve(__dirname, "../../../internal/listquery/testdata/searches.json"), "utf8")) as { things: Thing[]; searches: Record<string, string[]> };

const by = (t: Thing): Findable => ({ names: [t.name], text: [t.note], owners: [{ address: t.owner, name: t.person }] });
const found = (typed: string, bestFirst?: boolean) => findRows(things, typed, by, bestFirst).map((t) => t.name);

it.each(Object.entries(searches))("finds for %s what the server finds, in its order", (typed, names) => {
  expect(found(typed)).toEqual(names);
});

it("keeps the order of the rows where one was chosen, and where nothing is typed", () => {
  expect(found("example", false)).toEqual(["Example", "Harbor", "The example shop", "Zephyr examples"]);
  expect(found("  ")).toEqual(things.map((t) => t.name));
});

it("compares an address that stands in place of a name as an address", () => {
  expect(findRows(things, "example.com", (t) => ({ names: [t.name], owners: [{ address: t.owner, name: t.owner }] }))).toEqual([]);
});
