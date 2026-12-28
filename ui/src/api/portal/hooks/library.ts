import { useCallback, useEffect } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { toast } from "@/lib/toast";
import { apiFetch, apiFetchRaw, ApiError } from "../client";

// A person's library (#2504, #2509): what they opened, what they starred, and
// the trash, unused assets and possible duplicates they tidy their assets
// from. Every list is read by the server under the reach rule, so an item the
// caller can no longer open is simply absent.

/** What can be put in the Trash of Assets: saved views (#2505) too. */
export type TrashKind = "asset" | "collection" | "view";

/** What a person opens and stars (#3654). A file is opened and never starred. */
export type LibraryKind = TrashKind | "project" | "page" | "file" | "prompt" | "automation" | "application" | "site";

/** An application and a site are known by their name, everything else by its id. */
export interface LibraryItem {
  kind: LibraryKind;
  id: string;
  name: string;
  content_type?: string;
  owner_email?: string;
  /** When last opened (recents) or starred (favorites). */
  at: string;
  /** When the item last changed (#2734). */
  updated_at?: string;
  /** How many a collection holds. */
  assets?: number;
  /** A project's open work, and who leads it. */
  open_items?: number;
  late_items?: number;
  lead_email?: string;
  lead_persona?: string;
  /** Who last changed a knowledge page. */
  changed_by?: string;
  /** Where a file is, and its size. */
  library?: string;
  library_name?: string;
  path?: string;
  size_bytes?: number;
  /** Who has a prompt, and how often it was run. */
  available_to?: "everyone" | "personas" | "shared" | "owner";
  personas?: string[];
  runs?: number;
  /** How the last run of an automation ended. */
  last_run?: "succeeded" | "failed";
  /** What release the last environment of an application is on. */
  environment?: string;
  release?: number;
  /** Where visitors reach a site. */
  address?: string;
}

export interface TrashItem {
  kind: TrashKind;
  id: string;
  name: string;
  content_type?: string;
  owner_email?: string;
  deleted_at: string;
  purge_at?: string;
}

export interface TrashPage {
  items: TrashItem[];
  total: number;
  retention_days: number;
}

export interface UnusedItem {
  id: string;
  name: string;
  content_type?: string;
  owner_email?: string;
  status?: string;
  opens: number;
  last_opened?: string;
  created_at: string;
}

export interface UnusedPage {
  items: UnusedItem[];
  total: number;
  days: number;
}

export interface DuplicateMember {
  id: string;
  name: string;
  owner_email?: string;
  version: number;
  updated_at: string;
  status?: string;
  opens: number;
}

export interface DuplicateGroup {
  digest: string;
  similarity: number;
  members: DuplicateMember[];
}

/** A write the server answers 204 to: no body to parse. */
async function send(path: string, method: string, body?: unknown): Promise<void> {
  const res = await apiFetchRaw(path, {
    method,
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!res.ok) {
    const detail = await res.json().catch(() => ({ detail: res.statusText }));
    throw new ApiError(res.status, detail.detail || res.statusText, detail);
  }
}

const recentsKey = ["library", "recents"] as const;
const favoritesKey = ["library", "favorites"] as const;

interface Asked {
  /** At most this many. */
  limit?: number;
  /** Only these kinds; all of them when it is left out. */
  kinds?: LibraryKind[];
  enabled?: boolean;
}

/** The last starred first, or by name. */
export type StarOrder = "added" | "name";

const queryOf = ({ limit, kinds = [], sort }: Pick<Asked, "kinds"> & { limit: number; sort?: StarOrder }) =>
  new URLSearchParams([["limit", String(limit)], ...kinds.map((k) => ["kind", k]), ...(sort ? [["sort", sort]] : [])]).toString();

const readList = (list: "recents" | "favorites", query: string) => apiFetch<{ items: LibraryItem[] }>(`/${list}?${query}`).then((r) => r.items);

/** The items the caller opened, the last opened first. */
export function useRecents({ limit = 20, kinds, enabled = true }: Asked = {}) {
  const query = queryOf({ limit, kinds });
  return useQuery({ queryKey: [...recentsKey, query], queryFn: () => readList("recents", query), enabled });
}

/** The items the caller starred, the last starred first or by name. */
export function useFavorites({ limit = 50, kinds, sort, enabled = true }: Asked & { sort?: StarOrder } = {}) {
  const query = queryOf({ limit, kinds, sort });
  return useQuery({ queryKey: [...favoritesKey, query], queryFn: () => readList("favorites", query), enabled });
}

/** The assets the caller has marked as a draft, the last changed first. */
export function useMyDrafts(enabled: boolean) {
  return useQuery({
    queryKey: ["assets", "my-drafts"],
    queryFn: () => apiFetch<{ items: { id: string; name: string; updated_at?: string }[]; total: number }>("/assets/list?f.scope=mine&f.status=draft&sort=-updated&per_page=5"),
    enabled,
  });
}

/** Every item of a kind the caller starred, by id: the list of favorites ends at its limit. */
function useStarred(kind: LibraryKind, enabled: boolean) {
  return useQuery({
    queryKey: [...favoritesKey, "ids", kind],
    queryFn: () => apiFetch<{ ids: string[] }>(`/favorites/ids?kind=${kind}`).then((r) => r.ids),
    enabled,
  });
}

/** Whether an item is among the caller's favorites; enabled false reads
 *  nothing, for a caller that already knows. */
export function useIsFavorite(kind: LibraryKind, id: string, enabled = true): boolean {
  return !!useStarred(kind, enabled).data?.includes(id);
}

/** Stars or un-stars an item. */
export function useSetFavorite() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ kind, id, on }: { kind: LibraryKind; id: string; on: boolean }) =>
      send(`/favorites/${kind}/${encodeURIComponent(id)}`, on ? "PUT" : "DELETE"),
    onSuccess: (_, { kind }) => {
      void qc.invalidateQueries({ queryKey: favoritesKey });
      // The list of assets says of each row whether it is starred, and can be
      // narrowed to those that are (#3073).
      if (kind === "asset") {
        for (const key of [["assets"], ["search-assets"], ["asset-facets"]]) void qc.invalidateQueries({ queryKey: key });
      }
    },
  });
}

/**
 * The stars of a list whose rows do not say whether they are starred: what a
 * row of the list takes for one item. Nothing while `enabled` is false, as in
 * an administrator's list of everybody's items.
 */
export function useStars(kind: LibraryKind, enabled = true) {
  const { data } = useStarred(kind, enabled);
  const { mutate } = useSetFavorite();
  if (!enabled || !data) return () => ({});
  const starred = new Set(data);
  return (id: string) => ({
    starred: starred.has(id),
    onStar: () => mutate({ kind, id, on: !starred.has(id) }, { onError: (e) => toast({ text: `Your favorites could not be updated. ${e.message}` }) }),
  });
}

/** Reports that the caller opened an item. Failures are ignored: an open that
 *  goes unrecorded costs a Recent entry, never the page. */
export function recordOpen(kind: LibraryKind, id: string): Promise<void> {
  return send("/recents", "POST", { kind, id }).catch(() => undefined);
}

/** Reports the open of an item once it has loaded (id set), and again when
 *  the page moves to another item. */
export function useRecordOpen(kind: LibraryKind, id: string | undefined) {
  const again = useAgainRecents();
  useEffect(() => {
    if (id) void recordOpen(kind, id).then(again);
  }, [kind, id, again]);
}

/** Reads the lists of what was opened again: Home has the item first when the reader goes back to it. */
export function useAgainRecents() {
  const qc = useQueryClient();
  return useCallback(() => qc.invalidateQueries({ queryKey: recentsKey }), [qc]);
}

export function useRestore() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ kind, id }: { kind: TrashKind; id: string }) =>
      apiFetch<{ status: string }>(`/trash/${kind}/${encodeURIComponent(id)}/restore`, { method: "POST" }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["library"] }),
  });
}
