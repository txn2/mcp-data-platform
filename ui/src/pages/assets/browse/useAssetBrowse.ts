import { readFailed } from "@/lib/readFailed";
import { searchTooShort } from "@/lib/typedSearch";
import {
  useAssetFacets,
  useInfiniteAssets,
  useInfiniteSearchAssets,
  useThreadCounts,
} from "@/api/portal/hooks";
import type { AssetQueryFilters, AssetStatusFilter } from "@/api/portal/hooks/assets";
import type {
  Asset,
  AssetFacets,
  FacetCount,
  PaginatedResponse,
  ScoredAsset,
  ShareSummary,
} from "@/api/portal/types";
import type { AssetSortKey, ListSort } from "@/components/listSort";
import { loadMoreState } from "@/components/listView";
import type { Scope } from "@/components/ScopeFilter";
import { useDebounced } from "@/lib/useDebounced";
import type { DisplayAsset } from "./types";

export interface AssetBrowseFilters {
  scope: Scope;
  /** The raw search box value; the hook owns its debounce. */
  search: string;
  contentType: string;
  tag: string;
  /** Owner addresses an asset must have one of: the Author filter. */
  owners: string[];
  sort: ListSort<AssetSortKey>;
  /** A status, or "none"; absent is any (#2502). */
  status?: AssetStatusFilter;
  /** Only Verified assets (#2503). */
  verified?: boolean;
  /** Only the assets the caller starred (#3073). */
  starred?: boolean;
}

export interface AssetBrowse {
  /** The rows to render, in the server's order. */
  displayItems: DisplayAsset[];
  assets: Asset[];
  threadCounts?: Record<string, number>;
  shareSummaries?: Record<string, ShareSummary>;
  /** The server's count of every row the scope, query and filters cover. */
  total?: number;
  /** The tags and authors of the assets the scope and filters cover. */
  tagFacets: FacetCount[];
  authorFacets: FacetCount[];
  isLoadingList: boolean;
  /** The list did not load, so whether it holds anything is not known (#3545). */
  loadFailed: boolean;
  retry: () => void;
  /** Whether the debounced query is non-empty; it is ranked by relevance. */
  searching: boolean;
  /** The debounced, trimmed query — what the result copy quotes back. */
  query: string;
  /** The query has fewer letters than a search waits for (#3251), so none runs. */
  tooShort: boolean;
  canLoadMore: boolean;
  loadingMore: boolean;
  loadMore: () => void;
  /** The server-side filters in force, which "Select all matching" reads by (#2507). */
  filters: AssetQueryFilters;
}

/**
 * useAssetBrowse resolves the Assets list for one set of filters.
 *
 * Every scope, the search and every filter run on the server over exactly the
 * assets the caller can open (#2500): a listing pages in the chosen order, a
 * search pages by relevance, and both report the count of all their rows. The
 * caller's permission on each row they do not own comes back with the page.
 */
export function useAssetBrowse({
  scope,
  search,
  contentType,
  tag,
  owners,
  sort,
  status,
  verified,
  starred,
}: AssetBrowseFilters): AssetBrowse {
  const debouncedSearch = useDebounced(search, 300);
  const query = debouncedSearch.trim();
  const tooShort = searchTooShort(query);
  const searching = query.length > 0 && !tooShort;

  const filters = { ...queryFilters(scope, owners, contentType, tag), ...markFilters(status, verified), ...starredFilter(starred) };
  // The listing stays mounted while a search runs, so clearing the box returns
  // to the page already loaded.
  const listQuery = useInfiniteAssets({ ...filters, sort: sort.key, dir: sort.dir });
  const searchQuery = useInfiniteSearchAssets(searching ? query : "", filters);
  const facets = useAssetFacets(filters);

  const active = searching ? searchQuery : listQuery;
  // While the box holds one letter, the list waits for another (#3251).
  const assets = tooShort ? [] : searching ? rankedRows(searchQuery.data) : (listQuery.data?.data ?? []);
  const page = active.data as PaginatedResponse<unknown> | undefined;
  const displayItems = describeRows(assets, page);

  const { data: threadCounts } = useThreadCounts(
    "asset",
    assets.map((a) => a.id),
  );

  return {
    displayItems,
    assets,
    threadCounts,
    shareSummaries: page?.share_summaries,
    total: page?.total,
    ...facetLists(facets.data),
    isLoadingList: active.isLoading,
    loadFailed: shownFailed(active, tooShort),
    retry: () => void active.refetch(),
    searching,
    query,
    tooShort,
    ...loadMoreState([active]),
    filters,
  };
}

/** Whether the read behind the list failed; one letter in the box shows no list. */
function shownFailed(active: Parameters<typeof readFailed>[0], tooShort: boolean): boolean {
  return !tooShort && readFailed(active);
}

/** The Starred filter as the server reads it, left out when off (#3073). */
function starredFilter(starred: boolean | undefined): { starred?: true } {
  return starred ? { starred: true } : {};
}

/** Each row as the list shows it: described, and starred or not when the page says which rows the caller starred (#3073). */
function describeRows(assets: Asset[], page: PaginatedResponse<unknown> | undefined) {
  const starredIds = page?.starred ? new Set(page.starred) : undefined;
  return assets.map((asset) => ({
    ...describe(asset, page?.permissions),
    ...(starredIds ? { starred: starredIds.has(asset.id) } : {}),
  }));
}

/** The server-side filters, with the unset ones left out. */
function queryFilters(
  scope: Scope,
  owners: string[],
  contentType: string,
  tag: string,
): AssetQueryFilters {
  return {
    scope,
    owners: owners.length > 0 ? owners : undefined,
    content_type: contentType || undefined,
    tag: tag || undefined,
  };
}

/** The status and Verified filters, with the unset ones left out (#2502, #2503). */
function markFilters(status: AssetStatusFilter | undefined, verified: boolean | undefined): AssetQueryFilters {
  return { ...(status ? { status } : {}), ...(verified ? { verified: true } : {}) };
}

function rankedRows(data: PaginatedResponse<ScoredAsset> | undefined): Asset[] {
  return (data?.data ?? []).map((s) => s.asset);
}

function facetLists(data: AssetFacets | undefined): { tagFacets: FacetCount[]; authorFacets: FacetCount[] } {
  return { tagFacets: data?.tags ?? [], authorFacets: data?.authors ?? [] };
}

/**
 * A row for display. A row the caller does not own carries the permission a
 * share gives them and its owner, which is who the grid names as having
 * shared it.
 */
function describe(asset: Asset, permissions: PaginatedResponse<unknown>["permissions"]): DisplayAsset {
  const permission = permissions?.[asset.id];
  if (!permission) return { asset };
  return { asset, share: { shared_by: asset.owner_email || asset.owner_id, permission } };
}
