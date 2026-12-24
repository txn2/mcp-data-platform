import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { apiFetch, apiFetchRaw } from "../client";
import {
  useOffsetInfiniteQuery,
  toPaginated,
  type InfiniteResult,
} from "./infinite";
import type { ResolvedRef } from "@/lib/entityRefs";
import type {
  KnowledgePage,
  KnowledgePageInput,
  KnowledgePageListResponse,
  KnowledgePageVersionsResponse,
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
export const KNOWLEDGE_PAGE_SIZE = 100;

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

// useSearch fans one query across every source the caller can access (internal
// knowledge pages, the catalog, memory, insights, assets, prompts,
// endpoints, connections), returning results grouped by source with a coverage
// summary. It is the REST surface over the same router behind the MCP search
// tool. Disabled (no request) until query or entityUrns is non-empty, so an
// empty query falls back to the page's browse experience.
export function useSearch(
  query: string,
  params?: { entityUrns?: string[]; sources?: string[]; status?: string; limit?: number; attributes?: string[] },
) {
  const q = query.trim();
  const sp = new URLSearchParams();
  if (q) sp.set("q", q);
  for (const urn of params?.entityUrns ?? []) sp.append("entity_urns", urn);
  for (const src of params?.sources ?? []) sp.append("sources", src);
  for (const term of params?.attributes ?? []) sp.append("attr", term);
  if (params?.status) sp.set("status", params.status);
  if (params?.limit) sp.set("limit", String(params.limit));

  const hasEntityURNs = (params?.entityUrns?.length ?? 0) > 0;
  const filtered = (params?.attributes?.length ?? 0) > 0;
  return useQuery({
    queryKey: ["unified-search", q, params],
    // Free-text searches wait for the minimum query length; an entity-URN lookup
    // is exact, so it is exempt, and an attribute filter finds work with no
    // words at all (#3156).
    enabled: q.length >= MIN_SEARCH_LEN || hasEntityURNs || filtered,
    // A filter the server refuses is refused again; anything else gets the
    // usual few tries, never one after another without end.
    ...(filtered ? { retry: false } : {}),
    queryFn: () => apiFetch<SearchResponse>(`/search?${sp.toString()}`),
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

export function useKnowledgePageVersions(id: string | null) {
  return useQuery({
    queryKey: ["knowledge-page-versions", id],
    queryFn: () => apiFetch<KnowledgePageVersionsResponse>(`/knowledge-pages/${id}/versions`),
    enabled: !!id,
  });
}

export function useCreateKnowledgePage() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (input: KnowledgePageInput) =>
      apiFetch<KnowledgePage>(`/knowledge-pages`, { method: "POST", body: JSON.stringify(input) }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["knowledge-pages"] });
    },
  });
}

export function useUpdateKnowledgePage() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, input }: { id: string; input: KnowledgePageInput }) =>
      apiFetch<KnowledgePage>(`/knowledge-pages/${id}`, { method: "PUT", body: JSON.stringify(input) }),
    onSuccess: (_data, vars) => {
      void qc.invalidateQueries({ queryKey: ["knowledge-pages"] });
      void qc.invalidateQueries({ queryKey: ["knowledge-page", vars.id] });
      void qc.invalidateQueries({ queryKey: ["knowledge-page-versions", vars.id] });
    },
  });
}

/**
 * useRestoreBuiltinPages un-hides every hidden built-in knowledge page (#1390),
 * refreshed to the running release. Returns {restored} so the caller can say
 * whether anything came back.
 */
export function useRestoreBuiltinPages() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () =>
      apiFetch<{ restored: number }>(`/knowledge-pages/restore-builtin`, { method: "POST" }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["knowledge-pages"] });
    },
  });
}

export function useDeleteKnowledgePage() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      // apiFetchRaw does not throw on non-2xx, so check explicitly: a failed
      // delete must reject (not silently fire onSuccess and look deleted).
      const res = await apiFetchRaw(`/knowledge-pages/${id}`, { method: "DELETE" });
      if (!res.ok) {
        throw new Error(`Delete failed (${res.status})`);
      }
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["knowledge-pages"] });
    },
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

/**
 * PageEntityRef is a knowledge page's reference, resolved and access-filtered by
 * the server: only references the viewer can access are returned, each with its
 * display label. The id of an inaccessible entity is never included.
 */
export interface PageEntityRef {
  urn: string;
  type: string;
  label: string;
  exists: boolean;
  source: string;
}

/** useKnowledgePageRefs lists a page's stored entity references (#664). */
export function useKnowledgePageRefs(id: string) {
  return useQuery({
    queryKey: ["knowledge-page-refs", id],
    queryFn: () => apiFetch<{ refs: PageEntityRef[] }>(`/knowledge-pages/${id}/refs`),
    enabled: !!id,
  });
}

export interface LineageInsight {
  id: string;
  text: string;
  category: string;
  status: string;
  confidence: string;
  captured_by: string;
}

export interface LineageChangeset {
  id: string;
  change_type: string;
  created_at: string;
  rolled_back: boolean;
  source_insight_ids: string[];
}

export interface KnowledgePageLineage {
  insights: LineageInsight[];
  changesets: LineageChangeset[];
}

/** useKnowledgePageLineage returns the insights a page was synthesized from (#678). */
export function useKnowledgePageLineage(id: string) {
  return useQuery({
    queryKey: ["knowledge-page-lineage", id],
    queryFn: () => apiFetch<KnowledgePageLineage>(`/knowledge-pages/${id}/lineage`),
    enabled: !!id,
  });
}

/**
 * useSetKnowledgePageRefs replaces a page's manual references with the given URNs
 * (promoted/inline refs are preserved server-side). Requires apply_knowledge.
 */
export function useSetKnowledgePageRefs(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (urns: string[]) =>
      apiFetch<{ refs: PageEntityRef[] }>(`/knowledge-pages/${id}/refs`, {
        method: "PUT",
        body: JSON.stringify({ refs: urns }),
      }),
    // Seed the cache from the response so a follow-up edit reads the new set
    // immediately (no stale-closure overwrite between mutations).
    onSuccess: (data) => {
      qc.setQueryData(["knowledge-page-refs", id], data);
    },
  });
}

/**
 * KnowledgeGraphNode is one vertex of the corpus graph: a knowledge page, or an
 * entity some page references. Its id is the entity's serialized reference URN
 * (mcp:knowledge_page:<id> for a page), so page and entity vertices share one
 * namespace and a page-to-page reference lands on the page's own node.
 */
export interface KnowledgeGraphNode {
  id: string;
  type: string;
  label: string;
  /** False for a reference whose target no longer exists (a broken reference). */
  exists: boolean;
  /** True for a node backed by a knowledge page in this listing. */
  page: boolean;
  tags?: string[];
  updated_at?: string;
  /** On a script's node, how many files its runs produced that the viewer
   * cannot open (#1985): neither drawn nor named. */
  hidden_outputs?: number;
  /** On a script's node, true when its runs wrote more files than the graph
   * reads; the drawn outputs and the count cover the 50 most recent. */
  more_outputs?: boolean;
}

/** KnowledgeGraphEdge is one stored reference, from a page to what it
 * references, or from a script to a file its runs produced. */
export interface KnowledgeGraphEdge {
  source: string;
  target: string;
  type: string;
  /** How the reference came to be: promoted, manual, or inline for a page's
   * citation; produced for a script's output (#1985). */
  ref_source: string;
}

/**
 * KnowledgeGraphResponse is the corpus graph. Entities the viewer cannot access
 * are absent (neither node nor edge). Truncation is explicit: `truncated` with a
 * human-readable `notice`, never a silent cut.
 */
export interface KnowledgeGraphResponse {
  nodes: KnowledgeGraphNode[];
  edges: KnowledgeGraphEdge[];
  total_pages: number;
  truncated: boolean;
  notice?: string;
}

/**
 * useKnowledgeGraph loads the knowledge corpus as a graph (#1162): the pages and
 * the entities they reference, in one access-filtered request. The tag filter is
 * applied server-side (it narrows which pages are in the graph at all); free-text
 * search is a client-side focus over the returned nodes, so it does not refetch.
 */
export function useKnowledgeGraph(params?: { tag?: string; limit?: number }) {
  const sp = new URLSearchParams();
  if (params?.tag) sp.set("tag", params.tag);
  if (params?.limit) sp.set("limit", String(params.limit));
  const qs = sp.toString();
  return useQuery({
    queryKey: ["knowledge-graph", params?.tag ?? "", params?.limit ?? 0],
    queryFn: () => apiFetch<KnowledgeGraphResponse>(`/knowledge-pages/graph${qs ? `?${qs}` : ""}`),
    staleTime: 30_000,
  });
}

/** KnowledgeBacklink is a knowledge page that references an entity (reverse lookup). */
export interface KnowledgeBacklink {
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
