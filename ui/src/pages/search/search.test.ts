import { act, renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import type { SearchHit, SearchResponse } from "@/api/portal/types";
import { resolvePortal } from "@/lib/portalAccess";
import { bestFirst, hiddenCount, hitHref, hitWords } from "./hits";
import { forgetSearches, rememberSearch, useSearched } from "./lately";
import { matchPlaces, placesFor } from "./places";

const hit = (over: Partial<SearchHit>): SearchHit => ({ source: "assets", ref: "a1", text: "Q3 revenue", score: 0.5, ...over }) as SearchHit;
const lately = (who: string) => renderHook(() => useSearched(who)).result;

beforeEach(() => localStorage.clear());

describe("what was searched lately (#3291)", () => {
  it("is five at most, the newest first, each once", () => {
    for (const w of ["a", "b", "c", "d", "e", "f", " b "]) rememberSearch("ana", w);
    expect(lately("ana").current.words).toEqual(["b", "f", "e", "d", "c"]);
  });

  it("is never shown to somebody else in the same browser", () => {
    rememberSearch("ana", "salary review");
    expect(lately("ben").current.words).toEqual([]);
    rememberSearch("ben", "invoices");
    expect(localStorage.getItem("portal-searched")).not.toContain("salary");
  });

  it("is gone after signing out, and when it is cleared", () => {
    rememberSearch("ana", "one");
    forgetSearches();
    expect(lately("ana").current.words).toEqual([]);
    rememberSearch("ana", "two");
    const r = lately("ana");
    act(() => r.current.forget());
    expect(r.current.words).toEqual([]);
    expect(localStorage.getItem("portal-searched")).toBeNull();
  });

  it("survives storage that holds something else", () => {
    localStorage.setItem("portal-searched", '{"who":"ana","words":"x"}');
    expect(lately("ana").current.words).toEqual([]);
  });
});

describe("a result", () => {
  it("is named by its first line, and says why it matched when the service does", () => {
    expect(hitWords(hit({ text: "Q3 revenue\nBy region" }))).toEqual({ name: "Q3 revenue", more: "By region" });
    expect(hitWords(hit({ text: "Q3 revenue\nBy region", matched: ["title", "tags"] })).more).toBe("title · tags");
    expect(hitWords(hit({ text: "  " })).name).toBe("a1");
  });

  it("opens the thing itself, and an administrator's page only for an administrator", () => {
    expect(hitHref(hit({}), false)).toBe("/assets/a1");
    const tool = hit({ source: "tools", ref: "trino_query" });
    expect(hitHref(tool, false)).toBeUndefined();
    expect(hitHref(tool, true)).toMatch(/^\/admin\//);
  });

  it("is ordered with every other kind by how well it matches", () => {
    const found = {
      groups: [{ source: "assets", hits: [hit({ ref: "low", score: 0.2 })] }, { source: "prompts", hits: [hit({ ref: "high", score: 0.9 })] }],
      coverage: [{ source: "assets", withheld: 2 }, { source: "prompts" }],
    } as unknown as SearchResponse;
    expect(bestFirst(found).map((h) => h.ref)).toEqual(["high", "low"]);
    expect(hiddenCount(found)).toBe(2);
    expect(bestFirst(undefined)).toEqual([]);
  });
});

describe("the pages found by name", () => {
  const all = resolvePortal(undefined);
  it("offers administration to administrators alone", () => {
    expect(placesFor(all, false).some((p) => p.path.startsWith("/admin"))).toBe(false);
    expect(placesFor(all, true).some((p) => p.path === "/admin/keys")).toBe(true);
  });

  it("puts a name that starts with the letters before one that holds them", () => {
    const names = matchPlaces(placesFor(all, true), "se").map((p) => p.label);
    expect(names).toContain("Secrets");
    expect(names.indexOf("Secrets")).toBeLessThan(names.indexOf("Assets"));
    expect(matchPlaces(placesFor(all, true), "o").every((p) => /\bo/i.test(p.label))).toBe(true);
    expect(matchPlaces(placesFor(all, true), "  ")).toEqual([]);
  });
});
