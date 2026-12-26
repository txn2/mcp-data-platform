import { useQuery } from "@tanstack/react-query";
import type { Asset, SharePermission, ShareSummary } from "../types";
import { apiFetch, ApiError } from "../client";

// Saved views (#2505): a named set of filters over assets that keeps itself
// current as assets are added. A view stores filters, never assets; the
// server runs it for the person opening it, so two people opening one view
// see different results and the counts of what each can open alone.

export type ViewLayout = "grid" | "table" | "board_status" | "board_tag";
export type ViewPermission = "owner" | "editor" | "viewer";
export type ViewScope = "all" | "mine" | "shared";

/** A view's filters, as the server stores them. Every field is optional. */
export interface ViewFilters {
  scope?: ViewScope;
  q?: string;
  tags?: string[];
  authors?: string[];
  status?: string;
  verified?: boolean;
  content_types?: string[];
  collection_id?: string;
  created_from?: string;
  created_to?: string;
  updated_from?: string;
  updated_to?: string;
  source_connection?: string;
  source_target?: string;
}

export interface SavedView {
  id: string;
  owner_id?: string;
  owner_email: string;
  name: string;
  description: string;
  filters: ViewFilters;
  sort: string;
  layout: ViewLayout;
  created_at: string;
  updated_at: string;
  /** The caller's permission on the view. */
  permission: ViewPermission;
  /** Who the view is shared with, on the owner's reads only. */
  shares?: ViewShare[];
}

export interface ViewShare {
  id: string;
  view_id: string;
  shared_with_user_id?: string;
  shared_with_email?: string;
  shared_with_persona?: string;
  everyone?: boolean;
  permission: "viewer" | "editor";
  created_by?: string;
  created_at: string;
}

export interface FacetCount {
  value: string;
  count: number;
}

export interface ViewRun {
  view: SavedView;
  data: Asset[];
  total: number;
  limit: number;
  offset: number;
  groups: { statuses: FacetCount[]; tags: FacetCount[] };
  share_summaries?: Record<string, ShareSummary>;
  permissions?: Record<string, SharePermission>;
}

/** One audience a view is shared with. */
export interface ViewShareRequest {
  shared_with_email?: string;
  shared_with_persona?: string;
  everyone?: boolean;
  permission: "viewer" | "editor";
}

const viewsKey = ["views"] as const;
const viewKey = (id: string) => ["views", "one", id] as const;
const sharesKey = (id: string) => ["views", "shares", id] as const;

/** The caller's views and the views shared with them, newest change first. */
export function useViews() {
  return useQuery({
    queryKey: viewsKey,
    queryFn: () => apiFetch<{ views: SavedView[] | null }>("/views").then((r) => r.views ?? []),
  });
}

/** One view's definition. A view the caller may not open answers 404. */
export function useView(id: string) {
  return useQuery({
    queryKey: viewKey(id),
    queryFn: () => apiFetch<SavedView>(`/views/${encodeURIComponent(id)}`),
    enabled: !!id,
    retry: (count, err) => !(err instanceof ApiError && err.status < 500) && count < 2,
  });
}

/** Who a view is shared with. Only its owner or an administrator may read it. */
export function useViewShares(id: string, enabled = true) {
  return useQuery({
    queryKey: sharesKey(id),
    queryFn: () =>
      apiFetch<{ shares: ViewShare[] | null }>(`/views/${encodeURIComponent(id)}/shares`).then((r) => r.shares ?? []),
    enabled: enabled && !!id,
  });
}
