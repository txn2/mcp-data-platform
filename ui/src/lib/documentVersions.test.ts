import { describe, expect, it } from "vitest";

import type { FileVersion } from "@/api/portal/hooks/fileVersions";
import { findVersions, pairToCompare, versionBefore, versionName, whyIncomplete } from "./documentVersions";

const CUT = { truncated: true, limit_applied: 100_000, limit_unit: "rows" };
const v = (version: number, change: Partial<FileVersion> = {}) =>
  ({ id: `v${version}`, version, created_by: "lee@example.com", created_at: "2026-05-01T12:00:00Z", size_bytes: 1, content_type: "text/html", change_summary: "", ...change }) as FileVersion;
const numbers = (found: FileVersion[]) => found.map((x) => x.version);

describe("versionBefore", () => {
  it("passes over a version that is not whole, whatever order they come in", () => {
    const all = [v(1), v(4), v(3, { metadata: CUT }), v(2)];
    expect(versionBefore(all, 4)?.version).toBe(2);
    expect(versionBefore(all, 1)).toBeUndefined();
  });
});

describe("pairToCompare", () => {
  it("opens on the current one and the one before it", () => {
    expect(pairToCompare([v(3), v(2), v(1)], 3)).toEqual({ from: 2, to: 3 });
    expect(pairToCompare([v(3), v(2), v(1)], 2)).toEqual({ from: 1, to: 2 });
  });
  it("takes the newest two whole ones when the current one cannot be compared", () => {
    expect(pairToCompare([v(3, { metadata: CUT }), v(2), v(1)], 3)).toEqual({ from: 1, to: 2 });
    expect(pairToCompare([v(3), v(2), v(1)], 1)).toEqual({ from: 2, to: 3 });
  });
  it("has nothing to offer with fewer than two whole ones", () => {
    expect(pairToCompare([v(2, { metadata: CUT }), v(1)], 2)).toBeNull();
    expect(pairToCompare([], 1)).toBeNull();
  });
});

describe("findVersions", () => {
  const all = [v(17, { change_summary: "Fixed 7 totals" }), v(9, { metadata: CUT }), v(7), v(1, { created_by: "ana@example.com" })];
  const find = (typed: string) => numbers(findVersions(all, typed, (x) => (x.created_by.startsWith("ana") ? "Ana Lima" : "Lee"), { current: 17, published: 7 }));
  it("puts the version with that number first", () => expect(find("7").slice(0, 2)).toEqual([7, 17])); // a time zone can put a 7 in the others
  it("needs every word, in any order", () => {
    expect(find("totals fixed")).toEqual([17]);
    expect(find("fixed ana")).toEqual([]);
  });
  it("finds by person, date and mark", () => {
    expect(find("ana lima")).toEqual([1]);
    expect(find("live")).toEqual([7]);
    expect(find("incomplete")).toEqual([9]);
    expect(find("2026")).toHaveLength(4);
  });
  it("shows all when nothing is typed", () => expect(find("  ")).toEqual([17, 9, 7, 1]));
});

it("names a version by what it is now", () => {
  expect(versionName(v(3), { current: 3 })).toBe("Version 3 (current)");
  expect(versionName(v(4), { current: 3, waiting: 4 })).toBe("Version 4 (waiting for approval)");
  expect(versionName(v(2), { current: 3 })).toBe("Version 2");
});

it("says why only part was kept, with the limit when it is known", () => {
  expect(whyIncomplete(v(1, { metadata: CUT }))).toBe("The export reached its row limit of 100,000");
  expect(whyIncomplete(v(1, { metadata: { truncated: true } }))).toBe("The export reached a limit");
});
