import { describe, expect, it } from "vitest";

import type { Compared, Migration, MigrationReport, SchemaRow, Tried } from "@/api/appdb/migrations";
import { schemaOf } from "../Migrations";
import { appliedOf, asText, failureOf, kindWord, needsDecision, sayWhere, sayWorked, triedTables, waitingOf, whoActed, whyFailed } from "./story";
import { sayRefused } from "./TakeOver";
import { sayHowApplied } from "./Top";

const row = (name: string, migrations: number, application?: SchemaRow["application"]): SchemaRow => ({ name, exists: true, tables: 2, migrations, application });
const shop = { id: "app-shop", name: "shop", environments: ["prod"] };
const migration = (version: number, state: Migration["state"]): Migration => ({ version, name: `step ${version}`, state, up: "", transactional: true, created_at: "" });
const report = (...events: MigrationReport["events"] & object): MigrationReport => ({ current_version: 2, migrations: [migration(1, "applied"), migration(2, "applied"), migration(3, "pending")], drift: [], events });

it("tells the person of a release from its application", () => {
  expect(whoActed("ana@example.com (application shop (old))")).toEqual({ person: "ana@example.com", application: "shop (old)" });
  expect(whoActed("ana@example.com")).toEqual({ person: "ana@example.com" });
  expect(whoActed()).toEqual({ person: "" });
});

describe("the schemas", () => {
  it("say where each belongs", () => {
    expect(sayWhere(row("a", 0))).toBe("No migrations");
    expect(sayWhere(row("a", 1))).toBe("1 migration, not assigned to an application");
    expect(sayWhere(row("a", 54, { ...shop, environments: ["test", "prod"] }))).toBe("54 migrations, shop, test and prod");
  });
  it("need a decision without an application or a migration, unless they are gone", () => {
    expect(needsDecision(row("a", 3, shop))).toBe(false);
    expect(needsDecision(row("a", 3))).toBe(true);
    expect(needsDecision({ ...row("a", 3), exists: false })).toBe(false);
  });
  it("open at the one of the address, else at one that an application releases into", () => {
    const all = [row("a", 0), row("b", 3), row("c", 2, shop)];
    expect(schemaOf(all, "a")?.name).toBe("a");
    expect(schemaOf(all, "gone")?.name).toBe("c");
    expect(schemaOf(all.slice(0, 2), null)?.name).toBe("b");
    expect(schemaOf([], null)).toBeUndefined();
  });
});

describe("the migrations of a schema", () => {
  it("wait or are applied, the newest first", () => {
    expect(waitingOf(report()).map((m) => m.version)).toEqual([3]);
    expect(appliedOf(report()).map((m) => m.version)).toEqual([2, 1]);
  });
  it("name the failure of the next one until it is changed", () => {
    const failed = { event: "failed", version: 3, at: "" };
    expect(failureOf(report(failed))?.migration.version).toBe(3);
    expect(failureOf(report({ event: "edited", version: 3, at: "" }, failed))).toBeUndefined();
    expect(failureOf(report({ event: "failed", version: 2, at: "" }))).toBeUndefined();
  });
  it("say what people can do about a failure", () => {
    expect(whyFailed("SQLSTATE 55P03 (lock_not_available)")).toContain("in use for more than 10 seconds");
    expect(whyFailed("SQLSTATE 57014")).toContain("exceeded the query timeout");
    expect(whyFailed("some_error: column x exists.")).toBe("Database error: column x exists.");
    expect(whyFailed()).toBe("");
  });
  it("say how they get into the database", () => {
    const two = { environments: [{ name: "dev" }, { name: "prod" }] } as never;
    expect(sayHowApplied(row("shop", 3, shop), two, 2)).toBe("They are applied to this schema when a release of the application “shop” is promoted to prod.");
    expect(sayHowApplied(row("shop_dev", 3, { ...shop, environments: ["dev"] }), two, 1)).toBe("The next release of the application “shop” applies it.");
    expect(sayHowApplied(row("shop", 3, shop), undefined, 1)).toBe("The next release of the application “shop” applies it.");
  });
});

describe("a try", () => {
  it("says for each table what others can do with it meanwhile", () => {
    const tried = {
      migrations: [9], unplanned: [],
      objects: [
        { kind: "table", schema: "shop", name: "refunds", change: "new" }, { kind: "column", schema: "shop", table: "refunds", name: "id", change: "new" },
        { kind: "column", schema: "shop", table: "orders", name: "note", change: "removed" },
      ],
      locks: [{ relation: "shop.orders", mode: "ShareLock" }, { relation: "shop.orders", mode: "AccessExclusiveLock" }, { relation: "shop.customers", mode: "ShareRowExclusiveLock" }, { relation: "shop.stores", mode: "AccessShareLock" }],
    } as Tried;
    expect(triedTables(tried)).toEqual([
      { name: "shop.refunds", kind: "Table", changes: ["New table"], lock: { says: "new table, not in use yet", known: "" } },
      { name: "shop.orders", kind: "Table", changes: ["Removed: column note"], lock: { says: "the table cannot be read or changed", known: "ACCESS EXCLUSIVE" } },
      { name: "shop.customers", kind: "Table", changes: ["No data changes"], lock: { says: "the table can be read but not changed", known: "SHARE ROW EXCLUSIVE" } },
    ]);
  });
  it("says how far it came", () => {
    expect([sayWorked([]), sayWorked([9]), sayWorked([9, 10]), sayWorked([9, 10, 11])]).toEqual(["The migrations could not be tested", "Test of migration 9 was successful", "Tests of migrations 9 and 10 were successful", "Tests of migrations 9 to 11 were successful"]);
  });
});

it("writes the differences down for a message", () => {
  const compared: Compared = { schema: "shop", checked: true, checked_at: "", differences: [{ kind: "column", object: "orders.note", change: "changed", expected: "text", live: "integer" }, { kind: "row_security", object: "orders", change: "added" }] };
  expect(asText(compared)).toBe("Differences between the schema shop and its migrations:\nOnly in the database:\n- Row-level security orders\nDifferent:\n- Column orders.note, in the migrations: text, in the database: integer");
  expect(kindWord("event_trigger")).toBe("Event trigger");
});

it("says why a schema was not taken over, and when the settings can solve it", () => {
  expect(sayRefused({ message: "the connection is read-only", status: 409 })).toMatchObject({ settings: true, text: expect.stringContaining("Read-only") as string });
  expect(sayRefused({ message: "permission denied to create database", status: 422 })).toMatchObject({ settings: true, text: expect.stringContaining("CREATEDB") as string });
  expect(sayRefused({ message: "boom", status: 503 })).toMatchObject({ settings: false, text: expect.stringContaining("did not respond") as string });
  expect(sayRefused({ message: "the schema has migrations", status: 409 }).text).toMatch(/^The schema has migrations\. /);
});
