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

// useSearch fans one query across every source the caller can access (internal
// knowledge pages, the catalog, memory, insights, assets, prompts,
// endpoints, connections), returning results grouped by source with a coverage
// summary. It is the REST surface over the same router behind the MCP search
// tool. Disabled (no request) until query or entityUrns is non-empty, so an
// empty query falls back to the page's browse experience.
export function useSearch(query: string, params?: SearchParams) {
  const q = query.trim();
  const filtered = some(params?.attributes);
  return useQuery({
    queryKey: ["unified-search", q, params],
    // Free-text searches wait for the minimum query length; an entity-URN lookup
    // is exact, so it is exempt, and an attribute filter finds work with no
    // words at all (#3156).
    enabled: q.length >= MIN_SEARCH_LEN || some(params?.entityUrns) || filtered,
    // A filter the server refuses is refused again; anything else gets the
    // usual few tries, never one after another without end.
    ...(filtered ? { retry: false } : {}),
    queryFn: () => apiFetch<SearchResponse>(`/search?${searchQuery(q, params ?? {})}`),
  });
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
