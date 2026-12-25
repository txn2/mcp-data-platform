import { keepPreviousData, useInfiniteQuery, useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { basedOn, bulk, undoChange, type BulkResult, type UndoTicket } from "@/api/changes";
import { useServerList } from "@/api/list";
import { askTerms, type RowAttribute } from "@/components/attributes/termList";
import type { ListState } from "@/lib/list";
import { apiFetch } from "../client";
import type { Collection, CollectionConfig, SharePermission } from "../types";
import type { AssetRow, NamedRef, NewShare, SharedWith } from "./assetList";
import type { WhoCanOpen } from "./whoCanOpen";

// The lists of collections (#3360, #3450), the page of one (#3361) and its editor (#3362).

/** One of the first assets, for the picture of the collection. */
export interface FirstAsset {
  id: string;
  name: string;
  kind: string;
  content_type: string;
  thumbnail_version: number;
  thumbnail_dark_version: number;
  thumbnail_renderer?: number;
  has_thumbnail: boolean;
}

export interface CollectionRow {
  id: string;
  name: string;
  owner_email: string;
  description: string;
  updated_at: string;
  created_at?: string;
  sections: number;
  /** Also the ones the reader cannot open. */
  assets: number;
  first: FirstAsset[];
  tags: string[];
  mine: boolean;
  permission: "owner" | SharePermission;
  may_change: boolean;
  starred: boolean;
  shared?: SharedWith;
  owner_state?: "person" | "left" | "key";
  projects: NamedRef[];
  attributes: RowAttribute[];
}

export const COLLECTION_LISTS = ["collections", "list"];

export type CollectionListPath = "/collections/list" | "/collections/list?everyone=true";

export function useCollectionList(state: ListState, path: CollectionListPath = "/collections/list") {
  return useServerList<CollectionRow, { removed_filters?: string[] }>({ queryKey: COLLECTION_LISTS, people: ["owner"], ...askTerms(path, state) });
}

/** The collections whose name fits, for a picker. */
export const findCollections = (text: string, signal?: AbortSignal) =>
  apiFetch<{ items: CollectionRow[]; total: number }>(`/collections/list?${new URLSearchParams({ ...(text && { q: text }), per_page: "50" })}`, { signal });

export interface PageSection {
  id: string;
  title: string;
  description: string;
  assets: number;
}

export interface CollectionPageAnswer {
  id: string;
  name: string;
  description: string;
  config: CollectionConfig;
  owner_id: string;
  owner_email: string;
  created_at: string;
  updated_at: string;
  updated_by?: string;
  /** Who gave the reader access. */
  shared_by?: string;
  sections: PageSection[];
  assets: number;
  mine: boolean;
  can_edit: boolean;
  can_manage: boolean;
  who: WhoCanOpen;
}

const pageKey = (id: string) => ["collection", id, "page"];

export function useCollectionPage(id: string) {
  return useQuery({ queryKey: pageKey(id), queryFn: () => apiFetch<CollectionPageAnswer>(`/collections/${encodeURIComponent(id)}/page`), enabled: id !== "" });
}

/** An asset at its place in a collection. Without `asset` it is deleted, or closed to the reader. */
export interface PlacedAsset {
  id: string;
  section_id: string;
  position: number;
  asset_id: string;
  asset?: AssetRow;
}

const A_PAGE = 100;

export interface PlacedPage {
  items: PlacedAsset[];
  total: number;
}

/** The assets of a collection in its order, 100 at a time: all of them, one section, or the ones with these words. */
export function usePlacedAssets(id: string, { section, q = "" }: { section?: string; q?: string }, enabled = true) {
  return useInfiniteQuery({
    queryKey: ["collection", id, "assets", section ?? "", q],
    queryFn: ({ pageParam }) => {
      const asked = new URLSearchParams({ ...(section && { section }), ...(q && { q }), page: String(pageParam), per_page: String(A_PAGE) });
      return apiFetch<PlacedPage>(`/collections/${encodeURIComponent(id)}/assets/list?${asked}`);
    },
    initialPageParam: 1,
    getNextPageParam: (last, _, page) => (page * A_PAGE < last.total ? page + 1 : undefined),
    placeholderData: q ? keepPreviousData : undefined,
    enabled: enabled && id !== "",
  });
}

/** Every asset of a collection in its order, for its editor. */
export function useAllPlaced(id: string) {
  return useQuery({
    queryKey: ["collection", id, "assets", "all"],
    queryFn: async () => {
      const read = (page: number) => apiFetch<PlacedPage>(`/collections/${encodeURIComponent(id)}/assets/list?page=${page}&per_page=${A_PAGE}`);
      const first = await read(1);
      const others = Array.from({ length: Math.max(0, Math.ceil(first.total / A_PAGE) - 1) }, (_, i) => read(i + 2));
      return [first, ...(await Promise.all(others))].flatMap((p) => p.items);
    },
    enabled: id !== "",
  });
}

/** Reads again whatever shows a collection. */
export function againCollections(qc: QueryClient) {
  for (const key of ["collections", "collection", "collection-targets", "library", "assets", "shares"]) void qc.invalidateQueries({ queryKey: [key] });
}

export type CollectionBulk = { action: "share"; shares: NewShare[] } | { action: "add_to_project"; project_ids: string[] } | { action: "trash" };

/** Takes back a change to many: with its ticket, or out of Trash. */
export const takeBackCollections = (done: BulkResult & { undo?: UndoTicket }): (() => Promise<unknown>) | undefined => {
  if (done.action === "trash") return () => bulk("/trash/bulk", "restore", done.applied.map((id) => `collection:${id}`));
  const ticket = done.undo;
  return ticket && (() => undoChange(ticket));
};

export interface CollectionDraft {
  name?: string;
  description?: string;
  config?: CollectionConfig;
  sections?: { title: string; description?: string; items: { asset_id: string }[] }[];
}

/** Saves a collection, unless somebody else saved it after `since`. */
export function useSaveCollection(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ since, ...body }: CollectionDraft & { since?: string }) =>
      apiFetch<Collection>(`/collections/${encodeURIComponent(id)}`, { method: "PUT", headers: basedOn(since), body: JSON.stringify(body) }),
    onSuccess: () => againCollections(qc),
  });
}

/** Stars a collection or takes the star off. The lists show it at once. */
export function useStarCollection() {
  const qc = useQueryClient();
  const show = (id: string, starred: boolean) =>
    qc.setQueriesData<{ items?: CollectionRow[] }>({ queryKey: COLLECTION_LISTS }, (page) => (page?.items ? { ...page, items: page.items.map((c) => (c.id === id ? { ...c, starred } : c)) } : page));
  return useMutation({
    mutationFn: ({ id, on }: { id: string; on: boolean }) => apiFetch(`/favorites/collection/${encodeURIComponent(id)}`, { method: on ? "PUT" : "DELETE" }),
    onMutate: ({ id, on }) => show(id, on),
    onError: (_, { id, on }) => show(id, !on),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: COLLECTION_LISTS });
      void qc.invalidateQueries({ queryKey: ["library", "favorites"] });
    },
  });
}
