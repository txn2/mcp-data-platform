import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import { apiFetch } from "../client";
import {
  useOffsetInfiniteQuery,
  toPaginated,
  type InfiniteResult,
} from "./infinite";
import type { ResolvedRef } from "@/lib/entityRefs";
import type {
  KnowledgePage,
  KnowledgePageListResponse,
  ScoredKnowledgePage,
  SearchHit,
  SearchResponse,
} from "../types";
import { MIN_SEARCH_LEN } from "./shared";
import { compareOrdinal } from "@/lib/sortByName";

// KNOWLEDGE_PAGE_SIZE is the number of knowledge pages requested per page. It is
// set to the store's search-limit cap (100): any larger value collapses to the
// store's small fallback (limit over 100 falls back to 20), so 100 is the
// largest honored window. This makes the first page cover a whole knowledgebase
// of up to 100 pages, strictly more than the previous fixed `limit: 200`
// request (which the store silently collapsed to 20), while still paginating
// beyond that. The tag facet is derived from the loaded pages and so widens as
// more load (#972).
const KNOWLEDGE_PAGE_SIZE = 100;

const knowledgePageKey = (p: KnowledgePage): string => p.id;

// useInfiniteKnowledgePages accumulates knowledge-page list results so a
// deployment with more than one page of pages can reach all of them. The list
// endpoint returns a `{pages,total}` envelope, adapted to the shared
// PaginatedResponse shape here.
export function useInfiniteKnowledgePages(params?: {
  tag?: string;
  q?: string;
}): InfiniteResult<KnowledgePage> {
  return useOffsetInfiniteQuery<KnowledgePage>({
    queryKey: ["knowledge-pages", "infinite", params],
    pageSize: KNOWLEDGE_PAGE_SIZE,
    keyOf: knowledgePageKey,
    fetchPage: (offset, limit) => {
      const sp = new URLSearchParams();
      if (params?.tag) sp.set("tag", params.tag);
      if (params?.q) sp.set("q", params.q);
      sp.set("limit", String(limit));
      sp.set("offset", String(offset));
      return apiFetch<KnowledgePageListResponse>(
        `/knowledge-pages?${sp.toString()}`,
      ).then((r) => toPaginated(r.pages, r.total, limit, offset));
    },
  });
}

// --- Unified knowledge search (#661) ---

interface SearchParams {
  entityUrns?: string[];
  sources?: string[];
  status?: string;
  limit?: number;
  attributes?: string[];
}

function searchQuery(q: string, { entityUrns = [], sources = [], attributes = [], status, limit }: SearchParams): string {
  const sp = new URLSearchParams();
  if (q) sp.set("q", q);
  for (const [name, values] of [["entity_urns", entityUrns], ["sources", sources], ["attr", attributes]] as const) {
    for (const value of values) sp.append(name, value);
  }
  if (status) sp.set("status", status);
  if (limit) sp.set("limit", String(limit));
  return sp.toString();
}

const some = (list?: string[]) => (list?.length ?? 0) > 0;

const keyed = (hit: SearchHit) => `${hit.source}:${hit.dimension ?? ""}:${hit.ref}`;

/**
 * laidOver is the full answer with what the words found left where it was
 * (#3698): the rows somebody already sees do not move, and what the full search
 * adds comes after them, in its own order.
 */
export function laidOver(words: SearchResponse | undefined, full: SearchResponse | undefined): SearchResponse | undefined {
  if (!words || !full) return full ?? words;
  const ranked = (r: SearchResponse) => r.groups.flatMap((g) => g.hits).sort((a, b) => (a.rank ?? 0) - (b.rank ?? 0));
  const shown = ranked(words);
  const seen = new Set(shown.map(keyed));
  const hits = [...shown, ...ranked(full).filter((h) => !seen.has(keyed(h)))].map((h, i) => ({ ...h, rank: i + 1 }));
  const sources = [...new Set(hits.map((h) => h.source))];
  const counted = new Set(full.coverage.map((c) => c.source));
  return {
    ...full,
    groups: sources.map((source) => ({ source, hits: hits.filter((h) => h.source === source) })),
    // A kind that answered the words and not the full search keeps its number.
    coverage: [...full.coverage, ...words.coverage.filter((c) => !counted.has(c.source))],
    count: hits.length,
    // What the words found of a kind is there, but the rest of it is not.
    failed_sources: full.failed_sources,
  };
}

/** The words are given this one try: the full search follows whatever comes of it. */
const WORDS_ONCE = { retry: false, staleTime: 0 } as const;

// useSearch looks through every source the caller can access: projects, sites,
// pages, the catalog, assets and the rest, in results grouped by source with
// how many there are. It is the route over the router behind the MCP search
// tool. Nothing is asked until the query or entityUrns is there.
//
// Words are looked up first, which takes under a second whatever the embedding
// server does, and the full search then adds what is close in meaning (#3698).
// Both end, in the browser and on the server, when the query changes or the page
// is left (#3699).
export function useSearch(query: string, params: SearchParams = {}) {
  const q = query.trim();
  const inWords = q.length >= MIN_SEARCH_LEN;
  const filtered = some(params.attributes);
  const on = inWords || some(params.entityUrns) || filtered;
  const ask = (by: string) => ({ signal }: { signal: AbortSignal }) => apiFetch<SearchResponse>(`/search?${searchQuery(q, params)}${by}`, { signal });
  const words = useQuery({ queryKey: ["unified-search", "words", q, params], enabled: inWords, ...WORDS_ONCE, queryFn: ask("&by=words") });
  const full = useQuery({
    queryKey: ["unified-search", q, params],
    enabled: inWords ? !words.isPending : on,
    // A filter the server refuses is refused again; anything else gets the
    // usual few tries, never one after another without end.
    ...(filtered ? { retry: false } : {}),
    queryFn: ask(""),
  });
  const data = useMemo(() => laidOver(words.data, full.data), [words.data, full.data]);
  // The full search has still to answer: it is under way, or waits for the words.
  const looking = on && (full.isFetching || full.isPending);
  return { data, isFetching: looking, failureCount: full.failureCount, refetch: full.refetch, ...outcome(data, full) };
}

/** How a search came out: pending until there is something to show, failed only when there is nothing at all. */
function outcome(data: SearchResponse | undefined, full: { isError: boolean; error: Error | null; data?: SearchResponse }) {
  if (!data) return { isPending: !full.isError, isError: full.isError, error: full.error, missing: [], noMeaning: false };
  /** The kinds without an answer; "" stands for not knowing which. */
  const missing = full.isError ? [""] : (full.data?.failed_sources ?? []);
  return { isPending: false, isError: false, error: null, missing, noMeaning: Boolean(full.data?.meaning_missing) };
}

// --- Knowledge pages (#633) ---

export function useKnowledgePage(id: string | null) {
  return useQuery({
    queryKey: ["knowledge-page", id],
    queryFn: () => apiFetch<KnowledgePage>(`/knowledge-pages/${id}`),
    enabled: !!id,
  });
}

export function useSearchKnowledgePages(query: string, params?: { limit?: number }) {
  const q = query.trim();
  const search = new URLSearchParams({ q });
  if (params?.limit) search.set("limit", String(params.limit));
  return useQuery({
    queryKey: ["search-knowledge-pages", q, params],
    queryFn: () => apiFetch<ScoredKnowledgePage[]>(`/knowledge-pages/search?${search.toString()}`),
    enabled: q.length >= MIN_SEARCH_LEN,
  });
}

/**
 * useResolveRefs resolves a batch of entity-reference URNs (mcp:/urn:li:) to
 * display labels and existence for inline knowledge-page chips (#664). Returns a
 * Map keyed by URN. Disabled when there are no references.
 */
export function useResolveRefs(urns: string[]) {
  // Stable key independent of order/duplication so identical ref sets share a cache entry.
  const key = Array.from(new Set(urns)).sort(compareOrdinal).join("\n");
  return useQuery({
    queryKey: ["knowledge-page-refs-resolve", key],
    queryFn: () =>
      apiFetch<{ refs: ResolvedRef[] }>("/knowledge-pages/refs/resolve", {
        method: "POST",
        body: JSON.stringify({ urns }),
      }),
    enabled: urns.length > 0,
    staleTime: 60_000,
    select: (data): Map<string, ResolvedRef> => {
      const map = new Map<string, ResolvedRef>();
      for (const r of data.refs) map.set(r.urn, r);
      return map;
    },
  });
}

/** KnowledgeBacklink is a knowledge page that references an entity (reverse lookup). */
interface KnowledgeBacklink {
  id: string;
  slug: string;
  title: string;
}

/**
 * useKnowledgeBacklinks lists the knowledge pages that reference an entity (#664
 * Phase 4), so an entity view can surface "N knowledge pages reference this". The
 * server returns nothing for an entity the viewer cannot access.
 */
export function useKnowledgeBacklinks(urn: string | undefined) {
  return useQuery({
    queryKey: ["knowledge-backlinks", urn],
    queryFn: () =>
      apiFetch<{ pages: KnowledgeBacklink[] }>(
        `/knowledge-pages/backlinks?urn=${encodeURIComponent(urn ?? "")}`,
      ),
    enabled: !!urn,
  });
}
