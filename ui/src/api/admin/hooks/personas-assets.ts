import { useQuery, useInfiniteQuery, keepPreviousData } from "@tanstack/react-query";
import { apiFetch } from "../client";
import type {
  PersonaListResponse,
  APIRouteConnectionList,
  AdminAssetListResponse,
} from "../types";
import type { Asset } from "@/api/portal/types";
import { ASSET_PAGE_SIZE, assetKey, nextOffset, useInfiniteResult, type InfiniteAssetsResult } from "@/api/portal/hooks/assets";

// ---------------------------------------------------------------------------
// Personas
// ---------------------------------------------------------------------------

export function usePersonas(enabled = true) {
  return useQuery({
    queryKey: ["personas"],
    queryFn: () => apiFetch<PersonaListResponse>("/personas"),
    enabled,
  });
}

/**
 * The api-kind connections and the operations each one's catalog declares,
 * narrowed by no persona.
 *
 * Deliberately not the caller-scoped /apis routes: those are route-policy
 * filtered for whoever is asking, and an operator writing rules for one
 * persona is not that persona — a listing narrowed by the operator's own rules
 * would hide exactly the operations they are trying to grant back.
 */
export function useAPIRouteConnections(enabled = true) {
  return useQuery({
    queryKey: ["api-route-connections"],
    queryFn: () => apiFetch<APIRouteConnectionList>("/api-route-connections"),
    enabled,
  });
}

// ---------------------------------------------------------------------------
// Assets (admin-scoped)
// ---------------------------------------------------------------------------

interface AdminAssetsParams {
  search?: string;
}

// useInfiniteAdminAssets is the admin-scoped, paginated asset list: it
// accumulates pages so an admin viewing a deployment with more than one page of
// assets can load them all, exposing a single merged page plus the
// fetchNextPage/hasNextPage controls a "Load more" affordance needs.
export function useInfiniteAdminAssets(
  params: AdminAssetsParams = {},
): InfiniteAssetsResult<Asset> {
  // No refetchInterval: an infinite query re-polls every accumulated page on
  // each tick, so a periodic refetch would multiply request volume as the admin
  // loads more. Freshness comes from query invalidation on mutations and
  // window-focus refetch instead.
  const q = useInfiniteQuery({
    queryKey: ["admin", "assets", "infinite", params],
    initialPageParam: 0,
    queryFn: ({ pageParam }) => {
      const sp = new URLSearchParams();
      if (params.search) sp.set("search", params.search);
      sp.set("limit", String(ASSET_PAGE_SIZE));
      sp.set("offset", String(pageParam));
      return apiFetch<AdminAssetListResponse>(`/assets?${sp.toString()}`);
    },
    getNextPageParam: (_last, all) => nextOffset(all),
    placeholderData: keepPreviousData,
  });

  return useInfiniteResult(q, assetKey);
}
