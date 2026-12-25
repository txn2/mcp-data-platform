import { describe, expect, it } from "vitest";

import type { Finding, Health, HealthDay } from "@/api/appdb/health";
import { mockDatabase } from "@/mocks/data/databases";
import { sayTold } from "./Alerts";
import { lastDays, sayGrowth } from "./Numbers";
import { fineOf, sayFinding, sayLimit, sectionName, sessionsOf, sortFindings } from "./sayFindings";

const calm = (): Health => ({
  generated_at: "2026-01-10T10:00:00Z", status: "healthy", findings: [],
  server: { version: "17.2", database: "shop", size_bytes: 1, tables: 3, transaction_id_age: 5, cache_hit_ratio: 0.99, in_recovery: false },
  connections: { max: 100, total: 23 }, sessions: [], blocking: [], statements: { installed: true, top: [], hidden_other_roles: 0 }, extensions: [], errors: [],
  drift: { checked_at: "2026-01-10T09:00:00Z", differences: 0, schemas: ["shop"], unchecked: [] },
});
const finding = (more: Partial<Finding>): Finding => ({ kind: "connections", level: "warning", value: 1, ...more });

describe("a finding in words", () => {
  it("says what holds a lock, and how long it lasts", () => {
    expect(sayFinding(finding({ kind: "blocking", pid: 12, value: 130, blocked_by: [4, 5] }), calm())).toEqual({ title: "Process 12 has been waiting for 2 minutes", text: "Processes 4 and 5 hold a lock that it needs." });
    expect(sayFinding(finding({ kind: "blocking", pid: 12, value: 130, blocked_by: null }), calm()).text).toBe("Another process holds a lock that it needs.");
  });

  it("says the limit that it passed", () => {
    expect(sayFinding(finding({ kind: "idle_in_transaction", value: 840, threshold: 300 }), calm()).text).toMatch(/Warning from 5 minutes on\.$/);
    expect(sayFinding(finding({ level: "critical", threshold: 95 }), calm())).toMatchObject({ title: "23 of 100 connections are in use", text: expect.stringMatching(/Critical from 95% on\.$/) as string });
  });

  it("leads to where it is solved", () => {
    expect(sayFinding(finding({ kind: "drift", value: 1 }), calm())).toMatchObject({ title: "1 thing differs from the migrations", to: "migrations" });
    expect(sayFinding(finding({ kind: "dead_tuples", value: 31.4, table: "public.sessions" }), calm())).toMatchObject({ title: "31% of the rows of sessions are dead", to: "maintenance" });
  });

  it("has a title for one that it does not know", () => {
    expect(sayFinding(finding({ kind: "comets" as never }), calm()).title).toBe("Something was found that this page has no words for");
  });
});

it("puts the worst first, and keeps what is only worth a look apart", () => {
  const { attention, look } = sortFindings({ ...calm(), findings: [finding({ level: "info" }), finding({ level: "warning" }), finding({ level: "critical" })] });
  expect(attention.map((f) => f.level)).toEqual(["critical", "warning"]);
  expect(look).toHaveLength(1);
});

it("gives a wait the sessions that hold the lock, and any other finding its own", () => {
  const health = mockDatabase("acme-shop").health;
  const wait = health.findings!.find((f) => f.kind === "blocking")!;
  expect(sessionsOf(wait, health).holders.map((h) => h.pid)).toEqual(wait.blocked_by);
  const stuck = health.findings!.find((f) => f.kind === "idle_in_transaction")!;
  expect(sessionsOf(stuck, health).own?.pid).toBe(stuck.pid);
});

describe("what is fine", () => {
  it("names everything that was read and has no finding", () => expect(fineOf(calm())).toHaveLength(8));
  it("leaves out what has a finding, what could not be read and what was not compared", () => {
    const fine = fineOf({ ...calm(), findings: [finding({})], errors: [{ section: "tables", error: "refused" }], drift: null });
    expect(fine).not.toContain("Enough connections are free");
    expect(fine).not.toContain("No table has too many dead rows");
    expect(fine).not.toContain("The structure is as in the migrations");
    expect(fine).toHaveLength(5);
  });
  it("has a name for each part that was not read", () => {
    expect(sectionName("tables")).toBe("The tables");
    expect(sectionName("else")).toBe("A part of the database");
  });
});

it("says the next limit of a number", () => {
  const pct = (n: number) => `${n}%`;
  expect(sayLimit(20, { warning: 80, critical: 95 }, pct)).toBe("Warning from 80% on");
  expect(sayLimit(85, { warning: 80, critical: 95 }, pct)).toBe("Critical from 95% on");
  expect(sayLimit(85, { warning: 0, critical: 95 }, pct)).toBe("Critical from 95% on");
  expect(sayLimit(85, { warning: 0, critical: 0 }, pct)).toBe("");
  expect(sayLimit(85, undefined, pct)).toBe("");
});

describe("the last days", () => {
  const day = (date: string, size_bytes: number) => ({ date, size_bytes }) as HealthDay;
  it("leaves a day without a reading empty", () => {
    const { moments, found } = lastDays(3, [day("2026-03-01", 5), day("2026-03-03", 7)], new Date(2026, 2, 3, 12));
    expect(moments.map((m) => m.missing)).toEqual([false, true, false]);
    expect(found.map((d) => d?.size_bytes)).toEqual([5, undefined, 7]);
  });
  it("says how much it grew", () => {
    expect(sayGrowth(5e9, [day("a", 4e9), day("b", 5e9)])).toMatch(/more than 1 day ago$/);
    expect(sayGrowth(3e9, [day("a", 4e9), day("b", 5e9)])).toMatch(/less than/);
    expect(sayGrowth(4e9, [day("a", 4e9), day("b", 5e9)])).toMatch(/^No change/);
    expect(sayGrowth(4e9, [day("a", 4e9)])).toBe("Its growth is known after some days");
    expect(sayGrowth(4e9, undefined)).toBe("");
  });
});

it("says who is told", () => {
  expect(sayTold({ channels: ["store-operations"], people: ["a@example.com", "b@example.com"], personas: ["data-engineer"] })).toBe("#store-operations, everyone with the persona data-engineer and 2 people");
  expect(sayTold({ people: ["a@example.com"] })).toBe("1 person");
  expect(sayTold(undefined)).toBe("");
});
