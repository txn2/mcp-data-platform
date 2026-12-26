import { describe, expect, it } from "vitest";

import { byAssistant, nameOfChange, pageOf, sayNote, sayVersions, sayWhereItRuns, sentence } from "./words";

it("says a status with its number", () => {
  expect([
    sayNote({ kind: "blocked", count: 1 }), sayNote({ kind: "blocked", count: 2 }), sayNote({ kind: "migrations", count: 3, environment: "prod" }),
    sayNote({ kind: "unreleased", count: 1 }), sayNote({ kind: "unknown" }), sayNote({ kind: "nothing" }),
  ]).toEqual(["1 problem stops a release", "2 problems stop a release", "3 migrations waiting in prod", "1 unreleased part", "Status not available", "Nothing to release yet"]);
});

it("says what a release does to a part", () => {
  expect([sayVersions({ from: 0, to: 1 }), sayVersions({ from: 3, to: 0 }), sayVersions({ from: 10, to: 11 })]).toEqual(["new, version 1", "removed", "version 10 to 11"]);
  expect(nameOfChange({ kind: "site", id: "store-web/prod" })).toBe("store-web, prod");
  expect(nameOfChange({ kind: "script", id: "x1", name: "Save an order" })).toBe("Save an order");
  expect(nameOfChange({ kind: "script", id: "x1" })).toBe("automation that was deleted");
});

describe("where it runs", () => {
  const at = (name: string, release: number) => ({ name, release });
  it("names the first and the last environment", () => {
    expect(sayWhereItRuns([at("dev", 15), at("test", 15), at("prod", 14)])).toBe("Release 15 in dev, release 14 in prod");
    expect(sayWhereItRuns([at("dev", 1), at("prod", 0)])).toBe("Release 1 in dev, not in prod yet");
    expect(sayWhereItRuns([at("dev", 0), at("prod", 0)])).toBe("Never released");
  });
});

it("makes a sentence of what the server says, and keeps an address as it is", () => {
  expect(sentence("table a is read")).toBe("Table a is read.");
  expect(sentence(" Stop! ")).toBe("Stop!");
  expect(sentence("https://shop.example.com is not reached")).toBe("https://shop.example.com is not reached.");
  expect(sentence("")).toBe("");
});

it("says who stands behind what an assistant did", () => {
  expect(byAssistant({ by_agent: false })).toBe("");
  expect(byAssistant({ by_agent: true })).toBe("An assistant did it for this person");
  expect(byAssistant({ by_agent: true, decided_by: "approval" })).toBe("An assistant prepared it, and this person allowed it");
});

it("has an address for each tab", () => {
  expect(pageOf("a b")).toBe("/applications/a%20b");
  expect(pageOf("shop", "releases", "?q=3")).toBe("/applications/shop/releases?q=3");
});
