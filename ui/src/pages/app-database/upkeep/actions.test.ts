import { expect, it } from "vitest";

import { spell } from "../words";
import { actionIn, sayWhy } from "./actions";
import { scopeOf } from "./Upkeep";

it.each([
  ['VACUUM (ANALYZE) "public"."orders"', "vacuum", "orders"],
  ['vacuum (full, analyze) "shop"."orders"', "vacuum_full", "shop.orders"],
  ["VACUUM FULL public.orders;", "vacuum_full", "orders"],
  ["ANALYZE", "analyze", "all tables"],
  ['REINDEX TABLE CONCURRENTLY "public"."orders"', "reindex", "orders"],
])("%s is known by its work and its table", (statement, command, scope) => {
  expect(actionIn(statement)?.command).toBe(command);
  expect(scopeOf(statement)).toBe(scope);
});

it("does not call other work by one of these names", () => expect(actionIn("CREATE INDEX a ON b (c)")).toBeUndefined());

it("says why it was not done, and what an index build may leave behind", () => {
  const done = { id: "1", at: "", by: "", done: false, duration_ms: 0 };
  expect(sayWhy({ ...done, command: "vacuum", reason: "table_in_use" })).toContain("was not started");
  expect(sayWhy({ ...done, command: "reindex", reason: "too_long" })).toMatch(/10 minutes.*invalid index may remain/);
  expect(sayWhy({ ...done, command: "reindex", reason: "table_in_use" })).not.toContain("may remain");
  expect(sayWhy({ ...done, command: "vacuum" })).toBe("The operation was not completed.");
});

it("spells a time out", () => {
  expect([0, 1, 40, 119, 840, 7200, 200_000].map(spell)).toEqual(["1 second", "1 second", "40 seconds", "2 minutes", "14 minutes", "2 hours", "2 days"]);
});
