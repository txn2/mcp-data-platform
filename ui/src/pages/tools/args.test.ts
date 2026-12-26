import { expect, it } from "vitest";

import { argsOf, rowsOf, sayKind, sayValue } from "./args";

const SCHEMA = {
  type: "object",
  required: ["who", "lines"],
  $defs: { Address: { type: "object", required: ["city"], properties: { city: { type: "string" } } } },
  properties: {
    who: { $ref: "#/$defs/Address", description: "Where it goes." },
    lines: { type: "array", items: { type: "object", properties: { item: { type: "string" }, count: { type: "integer", minimum: 1 } } } },
    gift: { anyOf: [{ type: "boolean" }, { type: "null" }], default: false },
    size: { type: ["string", "null"], enum: ["S", "M", null] },
    day: { type: "string", format: "date" },
    tags: { type: "array", items: { type: "string" } },
    extra: {},
    session_id: { type: "string" },
  },
};

it("reads the arguments of a tool, with those inside them", () => {
  const args = argsOf(SCHEMA, ["session_id"]);
  expect(args.map((a) => [a.name, sayKind(a), a.needed])).toEqual([
    ["who", "Object", true], ["lines", "List of objects", true], ["gift", "Yes or no", false], ["size", "Text", false], ["day", "Date", false], ["tags", "List of text", false], ["extra", "Any value", false], ["session_id", "Text", true],
  ]);
  expect(args[0]).toMatchObject({ about: "Where it goes.", fields: [{ name: "city", needed: true }] });
  expect(args[3]!.choices).toEqual(["S", "M"]);
  expect(args[7]!.own).toBe(true);
  expect(rowsOf(args).map((r) => r.path)).toContain("lines.count");
});

it("ends at a schema that contains itself, and takes one that says nothing", () => {
  const loop = { type: "object", properties: { child: { $ref: "#" } } };
  expect(rowsOf(argsOf(loop)).length).toBeLessThan(10);
  expect(argsOf(undefined)).toEqual([]);
});

it("says a value as people do", () => {
  expect([sayValue(true), sayValue("a"), sayValue({ a: 1 })]).toEqual(["yes", "a", '{"a":1}']);
});
