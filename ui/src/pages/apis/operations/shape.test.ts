import { describe, expect, it } from "vitest";

import type { Shapes } from "@/api/apis/operations";
import { fieldsOf, kindOf, rowsOf, sampleOf, schemaText } from "./shape";

const shapes: Shapes = {
  Address: { type: "object", required: ["city"], properties: { street: { type: "string" }, city: { type: "string", description: "Where" } } },
  Category: { type: "object", required: ["name", "inside"], properties: { name: { type: "string" }, inside: { type: "array", items: { $ref: "#/shapes/Category" } } } },
  Loop: { $ref: "#/shapes/Loop" },
};
const rows = (name: string, ...open: string[]) => rowsOf(fieldsOf({ $ref: `#/shapes/${name}` }, shapes), shapes, new Set(open));

describe("kindOf", () => {
  it.each([
    [{ type: "string" }, "Text"], [{ type: "integer" }, "Whole number"], [{ type: "boolean" }, "Yes or no"],
    [{ type: "string", format: "date" }, "Date"], [{ type: "string", format: "date-time" }, "Date and time"],
    [{ type: ["string", "null"] }, "Text"], [{ enum: ["a"] }, "Text"], [{}, "Any value"], [undefined, "Any value"],
    [{ type: "array", items: { type: "string" } }, "List of texts"], [{ type: "array", items: { $ref: "#/shapes/Address" } }, "List of objects"],
    [{ type: "array" }, "List"], [{ $ref: "#/shapes/Address" }, "Object"], [{ $ref: "#/shapes/not-read" }, "Object"],
    [{ type: "object", additionalProperties: { type: "string" } }, "Object"], [{ oneOf: [{ type: "string" }, { type: "integer" }] }, "One of several types"],
    [{ $ref: "#/shapes/Loop" }, "Any value"],
  ])("says %j as %s", (schema, kind) => expect(kindOf(schema, shapes)).toBe(kind));
});

describe("rowsOf", () => {
  it("puts what is needed first", () => {
    expect(rows("Address").map((r) => [r.name, r.needed])).toEqual([["city", true], ["street", false]]);
  });

  it("opens a shape that holds itself one level at a time", () => {
    expect(rows("Category")).toHaveLength(2);
    const open = rows("Category", "/inside", "/inside/inside");
    expect(open.map((r) => r.level)).toEqual([0, 0, 1, 1, 2, 2]);
    expect(open[5]).toMatchObject({ name: "inside", open: false });
  });

  it("names the shape that still has to be read", () => {
    const [row] = rowsOf(fieldsOf({ properties: { more: { type: "array", items: { $ref: "#/shapes/Elsewhere" } } } }, shapes), shapes, new Set(["/more"]));
    expect(row).toMatchObject({ missing: "Elsewhere", open: false, kind: "List of objects" });
  });

  it("joins the parts of a shape that is made of several", () => {
    const fields = fieldsOf({ allOf: [{ $ref: "#/shapes/Address" }, { required: ["zip"], properties: { zip: { type: "string" } } }] }, shapes);
    expect(fields.map((f) => [f.name, f.needed])).toEqual([["city", true], ["zip", true], ["street", false]]);
  });
});

describe("sampleOf", () => {
  it("holds what is needed, and everything where nothing is", () => {
    expect(sampleOf({ $ref: "#/shapes/Address" }, shapes)).toEqual({ city: "<text>" });
    expect(sampleOf({ properties: { n: { type: "integer" }, on: { type: "boolean" }, day: { type: "string", format: "date" }, s: { enum: ["new", "old"] } } }, shapes)).toEqual({ n: 0, on: false, day: "<date>", s: "new" });
  });

  it("comes to an end for a shape that needs itself", () => {
    expect(JSON.stringify(sampleOf({ $ref: "#/shapes/Category" }, shapes)).length).toBeLessThan(500);
  });
});

it("writes the schema with every shape it needs, and no other", () => {
  const text = schemaText({ type: "array", items: { $ref: "#/shapes/Category" } }, shapes);
  const read = JSON.parse(text) as { items: { $ref: string }; $defs: object };
  expect(read.items.$ref).toBe("#/$defs/Category");
  expect(Object.keys(read.$defs)).toEqual(["Category"]);
  expect(text).not.toContain("#/shapes/");
});
