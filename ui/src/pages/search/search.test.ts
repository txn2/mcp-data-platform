import { act, renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import type { SearchHit, SearchResponse } from "@/api/portal/types";
import { bestCount, bestFirst, hiddenCount, hitHref, hitWords, sayMissing } from "./hits";
import { forgetSearches, rememberSearch, useSearched } from "./lately";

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

describe("the kinds that did not answer (#3699)", () => {
  it("are named as the portal names them, a long list cut short", () => {
    expect(sayMissing({ missing: [], noMeaning: false })).toBe("");
    expect(sayMissing({ missing: [""], noMeaning: false })).toBe("Some results are missing.");
    expect(sayMissing({ missing: ["assets"], noMeaning: false })).toBe("Results are missing from Assets.");
    expect(sayMissing({ missing: ["projects", "sites", "work"], noMeaning: false })).toBe("Results are missing from Projects, Sites and Epics and work items.");
    expect(sayMissing({ missing: ["projects", "sites", "assets", "memory", "scripts", "prompts"], noMeaning: false })).toBe("Results are missing from Projects, Sites, Assets and 3 more types.");
  });
});

describe("a result", () => {
  it("opens a project, a site, an application and a collection", () => {
    expect(["projects", "sites", "applications", "collections"].map((source) => hitHref(hit({ source, ref: "x1" }), false))).toEqual(["/projects/x1", "/sites/x1", "/applications/x1", "/collections/x1"]);
  });

  it("is named by its first line, and says why it matched when the service does", () => {
    expect(hitWords(hit({ text: "Q3 revenue\nBy region" }))).toEqual({ name: "Q3 revenue", more: "By region" });
    expect(hitWords(hit({ text: "Q3 revenue\nBy region", matched: ["title", "tags"] })).more).toBe("title · tags");
    expect(hitWords(hit({ text: "  " })).name).toBe("a1");
    expect(hitWords(hit({ source: "collections", text: "Sales\nAll of **regional sales**\nby week" })).more).toBe("All of regional sales by week");
    expect(hitWords(hit({ source: "calls", text: "Read it\nselect **x**" })).more).toBe("select **x**");
  });

  it("opens the thing itself, and an administrator's page only for an administrator", () => {
    expect(hitHref(hit({}), false)).toBe("/assets/a1");
    const tool = hit({ source: "tools", ref: "trino_query" });
    expect(hitHref(tool, false)).toBeUndefined();
    expect(hitHref(tool, true)).toMatch(/^\/admin\//);
  });

  it("stands where the server put it among those of every kind (#3589)", () => {
    const found = {
      groups: [{ source: "assets", hits: [hit({ ref: "first", score: 0.2, rank: 1 }), hit({ ref: "third", score: 1, rank: 3 })] }, { source: "prompts", hits: [hit({ ref: "second", score: 0.9, rank: 2 })] }],
      coverage: [{ source: "assets", withheld: 2 }, { source: "prompts" }],
    } as unknown as SearchResponse;
    expect(bestFirst(found).map((h) => h.ref)).toEqual(["first", "second", "third"]);
    expect(hiddenCount(found)).toBe(2);
    expect(bestFirst(undefined)).toEqual([]);
  });

  it("without a rank, from a server before this one, stays where it arrived", () => {
    const found = { groups: [{ source: "assets", hits: [hit({ ref: "a", score: 0.2 }), hit({ ref: "b", score: 0.1 })] }, { source: "prompts", hits: [hit({ ref: "c", score: 0.9 })] }], coverage: [] } as unknown as SearchResponse;
    expect(bestFirst(found).map((h) => h.ref)).toEqual(["a", "b", "c"]);
  });

  it("is a best match when it is a memory, a call or a session only if nothing better matches", () => {
    const of = (...sources: string[]) => bestCount(sources.map((source) => hit({ source })));
    expect(of("assets", "scripts", "prompts", "calls")).toBe(3);
    expect(of("assets", "calls", "calls")).toBe(1);
    expect(of("knowledge_pages", "assets", "memory", "assets")).toBe(2);
    expect(of("sessions", "calls", "assets")).toBe(3);
  });
});
