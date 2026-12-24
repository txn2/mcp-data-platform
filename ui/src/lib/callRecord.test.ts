import { describe, expect, it } from "vitest";

import { endingOf, firstLines, readsByName, sentByName, toCopy } from "./callRecord";

describe("one recorded call", () => {
  it("names what was sent, and leaves out the connection the record names already", () => {
    const sent = { connection: "warehouse", sql: "SELECT 1\nFROM t", limit: 100, custom_key: true };
    expect(sentByName(sent, "warehouse")).toEqual([
      { label: "Query", text: "SELECT 1\nFROM t", block: true },
      { label: "At most", text: "100", block: false },
      { label: "custom_key", text: "true", block: false },
    ]);
    expect(sentByName(sent)[0]).toEqual({ label: "Connection", text: "warehouse", block: false });
  });

  it("tells a search from the details of a request", () => {
    expect(sentByName({ query: "sales" })[0]!.label).toBe("Search for");
    expect(sentByName({ query: { days: 7 } })[0]).toMatchObject({ label: "Details", block: true });
    expect(sentByName({ none: null })[0]).toMatchObject({ text: "null", block: false });
  });

  it("copies the query when there is one", () => {
    expect(toCopy({ sql: "SELECT 1", limit: 1 })).toEqual({ text: "SELECT 1", what: "query" });
    expect(toCopy({ q: 1 }).text).toBe('{\n  "q": 1\n}');
  });

  it("reads by name only while that is easier", () => {
    expect(readsByName({ rows: Array.from({ length: 56 }, (_, i) => i) })).toBe(true);
    expect(readsByName({ rows: Array.from({ length: 57 }, (_, i) => i) })).toBe(false);
  });

  it("shows the first lines of a long reason", () => {
    expect(firstLines("a\nb", 2)).toEqual({ shown: "a\nb", count: 2, cut: false });
    expect(firstLines("a\nb\nc", 2)).toEqual({ shown: "a\nb", count: 3, cut: true });
  });

  it.each([
    [true, undefined, "done"],
    [false, "tool_error", "failed"],
    [false, "authorization_denied", "refused"],
    [false, "input_required", "waiting"],
    [true, "planned", "planned"],
  ] as const)("reads success %s with %s as %s", (success, error_category, ending) => {
    expect(endingOf({ success, error_category })).toBe(ending);
  });
});
