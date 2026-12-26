import { useMutation, useQuery } from "@tanstack/react-query";

import { apiFetch } from "../client";
import { saveSetting, useReread } from "./settingSections";

// The regions of the street maps (#3516). They are read with the section, and
// added, fetched again and deleted one by one.

/** In degrees. */
export interface MapBounds {
  min_lon: number;
  min_lat: number;
  max_lon: number;
  max_lat: number;
}

export interface MapArchive {
  size_bytes: number;
  /** The day the map was made, such as "20261202". */
  build: string;
  max_zoom: number;
}

export interface MapRegion {
  id: string;
  name: string;
  preset?: string;
  /** Somebody put the file into the bucket themselves. */
  origin: "fetch" | "upload";
  bounds: MapBounds;
  max_zoom: number;
  state: "queued" | "fetching" | "ready" | "failed";
  progress_bytes: number;
  total_bytes: number;
  /** Why it could not be fetched, in a sentence, and which of the reasons it is. */
  error?: string;
  error_kind?: string;
  /** What maps show now. A region that could not be renewed keeps the older one. */
  archive?: MapArchive;
}

export interface MapPreset {
  id: string;
  name: string;
  bounds: MapBounds;
}

export type RegionInput = { preset: string } | { id: string; name: string; bounds: MapBounds };

const REGIONS = "/settings/maps/regions";
const one = (id: string) => `${REGIONS}/${encodeURIComponent(id)}`;

function useRegionChange<V>(send: (value: V) => Promise<unknown>) {
  const reread = useReread("maps");
  return useMutation({ mutationFn: send, onSuccess: () => reread() });
}

export const useAddRegion = () => useRegionChange((input: RegionInput) => apiFetch(REGIONS, { method: "POST", body: JSON.stringify(input) }));
export const useRefreshRegion = () => useRegionChange((id: string) => apiFetch(`${one(id)}/refresh`, { method: "POST" }));
export const useDeleteRegion = () => useRegionChange((id: string) => saveSetting(one(id), undefined, undefined, "DELETE"));

/** Asking again later cannot help: the map source has nothing for this region. */
const NEVER = ["outside", "source_missing", "source_whole", "not_a_map"];
export const cannotBeFetched = (error: unknown): boolean => NEVER.includes((error as { body?: { failure?: string } } | null)?.body?.failure ?? "");

/** How large a region will be, with the detail that is saved. Nothing is stored. */
export const useRegionSize = (bounds: MapBounds | null) =>
  useQuery({
    queryKey: ["settings", "maps", "size", bounds],
    queryFn: () => saveSetting<{ size_bytes: number; max_zoom: number }>("/settings/maps/estimate", { bounds }, undefined, "POST"),
    enabled: bounds !== null,
    retry: false,
  });

/** The buckets of a storage connection. An error when it does not list them: the name is typed then. */
export const useBuckets = (connection: string | null) =>
  useQuery({
    queryKey: ["settings", "maps", "buckets", connection],
    queryFn: () => apiFetch<{ buckets: string[] }>(`/settings/maps/buckets?${new URLSearchParams({ connection: connection! })}`),
    enabled: connection !== null,
    retry: false,
  });
