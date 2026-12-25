import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { undoChange, type UndoTicket } from "@/api/changes";
import { listQuery, useServerList, type ListPlace } from "@/api/list";
import { askTerms, type RowAttribute } from "@/components/attributes/termList";
import type { ListState } from "@/lib/list";
import { apiFetch } from "../client";
import type { Asset, SharePermission } from "../types";

// The lists of assets (#3354, #3355, #3449), and what is done with many of
// them at once.

/** Who else can open a thing, told to its owner and administrators. */
export interface SharedWith {
  people: number;
  personas: number;
  signed_in: boolean;
  link: boolean;
  /** The one person, or the one persona, when it is only one. */
  person?: string;
  persona?: string;
}

export interface NamedRef {
  id: string;
  name: string;
}

export interface AssetRow extends Omit<Asset, "collections" | "provenance"> {
  kind: string;
  kind_label: string;
  mine: boolean;
  permission: "owner" | SharePermission;
  may_change: boolean;
  starred: boolean;
  /** An export that was cut at a limit. */
  incomplete: boolean;
  shared?: SharedWith;
  opens?: number;
  last_opened?: string;
  /** To administrators: whose it is has left, or it was made with a key. */
  owner_state?: "person" | "left" | "key";
  collections?: NamedRef[];
  projects: NamedRef[];
  attributes: RowAttribute[];
}

export interface AssetExtras {
  size_bytes?: number;
  /** Filters by something the reader lost. The list was read without them. */
  removed_filters?: string[];
  /** Unused: opens are counted from this day on. */
  opens_counted_since?: string | null;
}

/** Everything that lists assets, whatever part of them. */
export const ASSET_LISTS = ["assets", "list"];

export type AssetListPath = "/assets/list" | "/assets/list?everyone=true" | "/unused/list" | "/unused/list?everyone=true";

export function useAssetList(state: ListState, path: AssetListPath = "/assets/list") {
  return useServerList<AssetRow, AssetExtras>({ queryKey: ASSET_LISTS, people: ["owner"], ...askTerms(path, state) });
}

/** The assets whose words fit, for a picker. */
export const findAssets = (text: string, signal?: AbortSignal) =>
  apiFetch<{ items: AssetRow[]; total: number }>(`/assets/list?${new URLSearchParams({ ...(text && { q: text }), per_page: "50" })}`, { signal });

const MOST = 500;
const AT_ONCE = 200;

/** Every asset that matches, up to as many as can be changed at once. */
export async function allThatMatch(state: ListState, path: AssetListPath, total: number): Promise<AssetRow[]> {
  const asked = askTerms(path, state);
  const pages = Array.from({ length: Math.ceil(Math.min(total, MOST) / AT_ONCE) }, (_, i) => i + 1);
  const read = await Promise.all(pages.map((page) =>
    apiFetch<{ items: AssetRow[] }>(`${asked.path}${asked.path.includes("?") ? "&" : "?"}${listQuery({ ...asked.state, page }, AT_ONCE)}`)));
  return read.flatMap((p) => p.items).slice(0, MOST);
}

const NO_LIST: ListState = { q: "", filters: {}, sort: null, flipped: [], page: 1, layout: "rows", view: null };

/** Where an asset stands in the list it was opened from: of everybody's assets, of the reader's unused ones, or of all they can open. */
export function useAssetPlace(id: string, state: ListState | null, list: AssetListPath = "/assets/list") {
  const part = new URLSearchParams({ ...(list.startsWith("/unused") && { unused: "true" }), ...(list.includes("everyone") && { everyone: "true" }) });
  const asked = askTerms(`/assets/${encodeURIComponent(id)}/place${part.size ? `?${part}` : ""}`, { ...(state ?? NO_LIST), page: 1 });
  const query = listQuery(asked.state);
  const path = query ? `${asked.path}${asked.path.includes("?") ? "&" : "?"}${query}` : asked.path;
  return useQuery({ queryKey: [...ASSET_LISTS, "place", path], queryFn: () => apiFetch<ListPlace>(path), enabled: state !== null });
}

export interface NewShare {
  shared_with_email?: string;
  shared_with_persona?: string;
  permission: SharePermission;
}

export type AssetBulk =
  | { action: "add_tags" | "remove_tags"; tags: string[] }
  | { action: "add_to_collection"; collection_id: string; section_id?: string }
  | { action: "set_status"; status: string; note?: string; replaced_by?: string }
  | { action: "clear_status" | "delete" }
  | { action: "share"; shares: NewShare[] }
  | { action: "add_to_project"; project_ids: string[] };

export interface AssetBulkDone {
  applied: string[];
  skipped: { asset_id: string; reason: string }[];
  undo?: UndoTicket;
}

/** Reads again everything that shows an asset: a change to many may touch any of it. */
export function againAssets(qc: QueryClient) {
  for (const key of ["assets", "asset", "collections", "collection", "portal-tags", "library", "projects", "shares"]) void qc.invalidateQueries({ queryKey: [key] });
}

export const changeAssets = (ids: string[], change: AssetBulk) =>
  apiFetch<AssetBulkDone>("/assets/bulk", { method: "POST", body: JSON.stringify({ asset_ids: ids, ...change }) });

export function useChangeAssets() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ ids, change }: { ids: string[]; change: AssetBulk }) => changeAssets(ids, change),
    onSettled: () => againAssets(qc),
  });
}

/** Takes back a change to many: with its ticket, or out of Trash. */
export const takeBack = (done: AssetBulkDone, change: AssetBulk): (() => Promise<unknown>) | undefined => {
  if (change.action === "delete") return () => apiFetch("/trash/bulk", { method: "POST", body: JSON.stringify({ action: "restore", ids: done.applied.map((id) => `asset:${id}`) }) });
  const ticket = done.undo;
  return ticket && (() => undoChange(ticket));
};

/** Stars an asset or takes the star off. The lists show it at once. */
export function useStarAsset() {
  const qc = useQueryClient();
  type Page = { items?: AssetRow[] };
  const show = (id: string, starred: boolean) =>
    qc.setQueriesData<Page>({ queryKey: ASSET_LISTS }, (page) => (page?.items ? { ...page, items: page.items.map((a) => (a.id === id ? { ...a, starred } : a)) } : page));
  return useMutation({
    mutationFn: ({ id, on }: { id: string; on: boolean }) => apiFetch(`/favorites/asset/${encodeURIComponent(id)}`, { method: on ? "PUT" : "DELETE" }),
    onMutate: ({ id, on }) => show(id, on),
    onError: (_, { id, on }) => show(id, !on),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ASSET_LISTS });
      void qc.invalidateQueries({ queryKey: ["library", "favorites"] });
    },
  });
}
