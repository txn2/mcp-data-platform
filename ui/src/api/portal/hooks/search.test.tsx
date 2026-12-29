import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { SearchHit, SearchResponse } from "../types";
import { laidOver, useSearch } from "./knowledge-pages";

const hit = (ref: string, rank: number, source = "assets") => ({ source, ref, text: ref, score: 1, rank }) as SearchHit;
const answer = (hits: SearchHit[], over: Partial<SearchResponse> = {}): SearchResponse => ({
  groups: [...new Set(hits.map((h) => h.source))].map((source) => ({ source, hits: hits.filter((h) => h.source === source) })),
  coverage: [...new Set(hits.map((h) => h.source))].map((source) => ({ source, matched: hits.filter((h) => h.source === source).length })),
  count: hits.length, ranking: "hybrid", ...over,
}) as SearchResponse;
const order = (r?: SearchResponse) => r?.groups.flatMap((g) => g.hits).sort((a, b) => a.rank! - b.rank!).map((h) => h.ref);

/** One request to the search, answered when the test says so. */
interface Asked { url: URL; signal?: AbortSignal | null; answer: (body: SearchResponse, status?: number) => void }
let asked: Asked[];

beforeEach(() => {
  asked = [];
  vi.stubGlobal("fetch", vi.fn((url: string, init?: RequestInit) => new Promise<Response>((done, fail) => {
    init?.signal?.addEventListener("abort", () => fail(new DOMException("gone", "AbortError")));
    asked.push({ url: new URL(url, "http://portal.test"), signal: init?.signal, answer: (body, status = 200) => done(new Response(JSON.stringify(body), { status })) });
  })));
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function search(first: string) {
  const queries = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={queries}>{children}</QueryClientProvider>;
  return renderHook(({ q }) => useSearch(q, { limit: 5 }), { wrapper, initialProps: { q: first } });
}
const by = (a?: Asked) => a?.url.searchParams.get("by");
const reply = async (i: number, body: SearchResponse, status?: number) => act(async () => { asked[i]!.answer(body, status); });

describe("a search (#3698, #3699)", () => {
  it("shows what the words find, then adds the rest below without moving it", async () => {
    const { result } = search("harbor");
    await waitFor(() => expect(asked).toHaveLength(1));
    expect(by(asked[0])).toBe("words");
    expect(result.current.isPending).toBe(true);
    await reply(0, answer([hit("a", 1), hit("b", 2)], { ranking: "lexical" }));
    await waitFor(() => expect(order(result.current.data)).toEqual(["a", "b"]));
    expect(result.current.isFetching).toBe(true);
    expect(by(asked[1])).toBeNull();
    await reply(1, answer([hit("b", 1), hit("p", 2, "projects"), hit("a", 3), hit("c", 4)]));
    await waitFor(() => expect(order(result.current.data)).toEqual(["a", "b", "p", "c"]));
    expect(result.current.isFetching).toBe(false);
    expect(result.current.missing).toEqual([]);
  });

  it("ends both requests when the words change", async () => {
    const { rerender } = search("harbor");
    await waitFor(() => expect(asked).toHaveLength(1));
    rerender({ q: "harbor street" });
    await waitFor(() => expect(asked).toHaveLength(2));
    expect(asked[0]!.signal?.aborted).toBe(true);
    await reply(1, answer([]));
    await waitFor(() => expect(asked).toHaveLength(3));
    rerender({ q: "" });
    await waitFor(() => expect(asked[2]!.signal?.aborted).toBe(true));
  });

  it("names the kinds without an answer, and asks again", async () => {
    const { result } = search("harbor");
    await waitFor(() => expect(asked).toHaveLength(1));
    await reply(0, answer([], { failed_sources: ["memory"] }));
    await waitFor(() => expect(asked).toHaveLength(2));
    expect(result.current.missing).toEqual([]);
    await reply(1, answer([], { failed_sources: ["assets"] }));
    await waitFor(() => expect(result.current.missing).toEqual(["assets"]));
    act(() => void result.current.refetch());
    await waitFor(() => expect(asked).toHaveLength(3));
    expect(by(asked[2])).toBeNull();
    await reply(2, answer([hit("a", 1)]));
    await waitFor(() => expect(result.current.missing).toEqual([]));
  });

  it("goes on when the words are not answered, and keeps them when the rest is not", async () => {
    const { result } = search("harbor");
    await waitFor(() => expect(asked).toHaveLength(1));
    await reply(0, answer([]), 503);
    await waitFor(() => expect(asked).toHaveLength(2));
    expect(result.current.isPending).toBe(true);
    await reply(1, answer([]), 503);
    await waitFor(() => expect(result.current.isError).toBe(true));

    const other = search("quay");
    await waitFor(() => expect(asked).toHaveLength(3));
    await reply(2, answer([hit("a", 1)]));
    await waitFor(() => expect(asked).toHaveLength(4));
    await reply(3, answer([]), 503);
    await waitFor(() => expect(other.result.current.missing).toEqual([""]));
    expect(order(other.result.current.data)).toEqual(["a"]);
    expect(other.result.current.isError).toBe(false);
  });

  it("asks once, without words, for what refers to an entity", async () => {
    const queries = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    renderHook(() => useSearch("", { entityUrns: ["mcp:tag:pii"] }), { wrapper: ({ children }) => <QueryClientProvider client={queries}>{children}</QueryClientProvider> });
    await waitFor(() => expect(asked).toHaveLength(1));
    expect(by(asked[0])).toBeNull();
  });
});

describe("laidOver", () => {
  it("keeps the number of a kind that answered the words alone", () => {
    const merged = laidOver(answer([hit("m", 1, "memory")]), answer([hit("a", 1)], { failed_sources: ["memory"] }))!;
    expect(merged.coverage.map((c) => c.source)).toEqual(["assets", "memory"]);
    expect(merged.count).toBe(2);
  });
});
