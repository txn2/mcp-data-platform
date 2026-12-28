import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { apiFetch } from "../client";

export type SharedKind = "asset" | "collection" | "file" | "prompt";

/** One thing somebody shared with the reader, by its latest share (#3661). */
export interface SharedItem {
  kind: SharedKind;
  id: string;
  name: string;
  shared_by: string;
  shared_at: string;
  permission: "viewer" | "editor";
  /** The reader has not opened it. */
  new: boolean;
}

export interface SharedItemsQuery {
  /** Empty for all. */
  kinds: SharedKind[];
  unopened: boolean;
  limit: number;
}

/**
 * Assets, collections, files and prompts shared with the reader, the newest
 * first. It is read each time it is shown, since opening an item changes it.
 */
export function useSharedItems({ kinds, unopened, limit }: SharedItemsQuery, enabled = true) {
  const query = new URLSearchParams([...kinds.map((k) => ["kind", k]), ...(unopened ? [["unopened", "true"]] : []), ["limit", String(limit)]]).toString();
  return useQuery({
    queryKey: ["shared-items", query],
    queryFn: async () => (await apiFetch<{ items: SharedItem[] }>(`/shared-items?${query}`)).items,
    staleTime: 0,
    placeholderData: keepPreviousData,
    enabled,
  });
}
