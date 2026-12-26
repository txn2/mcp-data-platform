import { expect, it } from "vitest";

import type { DatabaseChoice } from "@/api/applications/list";
import { asName, asSchema, checkName, checkSchema, inputOf, newDraft, sayOrder, schemaProblem } from "./draft";

it("makes a name of what is typed", () => {
  expect(asName("  Order System (new) ")).toBe("order-system-new");
  expect(asSchema("Order System")).toBe("order_system");
  for (const wrong of ["2shop", "a--b", "a-", ""]) expect(checkName(wrong)).not.toBe("");
  expect(checkName("order-system-2")).toBe("");
  expect(checkSchema("_orders2")).toBe("");
  expect(checkSchema("2orders")).not.toBe("");
});

it("sends a database only with tables, and names a new schema after the application", () => {
  const draft = { ...newDraft(), name: "order-system", description: " Takes orders " };
  expect(inputOf(draft)).toEqual({ name: "order-system", description: "Takes orders", environments: ["dev", "prod"] });
  expect(inputOf({ ...draft, tables: "yes", connection: "acme-shop" })).toMatchObject({ connection: "acme-shop", schema: "order_system" });
  expect(inputOf({ ...draft, tables: "yes", connection: "acme-shop", schemaFrom: "old", schema: "orders" })).toMatchObject({ schema: "orders" });
});

it("says why a schema cannot be used", () => {
  const database = { connection: "acme-shop", schemas: [{ name: "shop", held_by: "shop" }, { name: "old" }] } as unknown as DatabaseChoice;
  expect(schemaProblem("shop", database)).toBe("The application shop uses the schema shop. Enter another name.");
  expect(schemaProblem("old", database)).toContain("select the existing one");
  expect(schemaProblem("new", database)).toBe("");
});

it("says the way of a release", () => {
  expect(sayOrder([])).toBe("");
  expect(sayOrder(["prod"])).toBe("Each release goes to prod at once, and people use it there.");
  expect(sayOrder(["dev", "test", "prod"])).toBe("A release goes to dev first. You then promote it to test, then to prod, which people and other systems use.");
});
