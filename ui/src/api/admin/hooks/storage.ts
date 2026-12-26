import { keepPreviousData, useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { apiFetch } from "../client";
import type { StorageFiles, StorageHistory, StorageReport } from "../types";
import { REFETCH_INTERVAL } from "./shared";

// Where the platform stores data, and how full it is (#2148, #3448).

const KEY = ["storage"] as const;
const FILES_AT_ONCE = 50;

/** Every store as it is now, read again while the page is open. */
export function useStorageReport() {
  return useQuery({
    queryKey: [...KEY, "report"],
    queryFn: () => apiFetch<StorageReport>("/storage"),
    refetchInterval: REFETCH_INTERVAL,
  });
}

/** The last measurement of each of the last days, by the reader's own midnight. */
export function useStorageHistory(store: string, days: number) {
  const params = new URLSearchParams({ store, days: String(days), step: "day", tz: Intl.DateTimeFormat().resolvedOptions().timeZone });
  return useQuery({
    queryKey: [...KEY, "history", store, days],
    queryFn: () => apiFetch<StorageHistory>(`/storage/history?${params}`),
    placeholderData: keepPreviousData,
  });
}

export interface FilesOf {
  of: "unused" | "missing";
  bucket: string;
  purpose: string;
}

/** The files that nothing uses, or the entries whose file is gone. */
export const useStorageFiles = (files: FilesOf, q: string) =>
  useInfiniteQuery({
    queryKey: [...KEY, "files", files, q],
    queryFn: ({ pageParam, signal }) => apiFetch<StorageFiles>(`/storage/files/list?${new URLSearchParams({ ...files, ...(q && { q }), page: String(pageParam), per_page: String(FILES_AT_ONCE) })}`, { signal }),
    initialPageParam: 1,
    getNextPageParam: ({ page, per_page, total }) => (page * per_page < total ? page + 1 : undefined),
    placeholderData: keepPreviousData,
  });
