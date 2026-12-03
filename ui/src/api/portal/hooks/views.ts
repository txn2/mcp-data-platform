import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { Asset, SharePermission, ShareSummary } from "../types";
import { apiFetch, apiFetchRaw, ApiError } from "../client";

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

/** A view's definition, as created or saved. */
export interface ViewDefinition {
  name: string;
  description?: string;
  filters: ViewFilters;
  sort?: string;
  layout?: ViewLayout;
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
const runKey = (id: string) => ["views", "run", id] as const;
const sharesKey = (id: string) => ["views", "shares", id] as const;

/** A write the server may answer 204 to: no body to parse. */
async function send<T>(path: string, method: string, body?: unknown): Promise<T | undefined> {
  const res = await apiFetchRaw(path, {
    method,
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!res.ok) {
    const detail = await res.json().catch(() => ({ detail: res.statusText }));
    throw new ApiError(res.status, detail.detail || detail.error || res.statusText, detail);
  }
  if (res.status === 204) return undefined;
  return (await res.json()) as T;
}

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

/** Runs a view for the caller: the assets it matches that they can open. */
export function useViewRun(id: string, limit = 50) {
  return useQuery({
    queryKey: [...runKey(id), limit],
    queryFn: () => apiFetch<ViewRun>(`/views/${encodeURIComponent(id)}/run?limit=${limit}&offset=0`),
    enabled: !!id,
    placeholderData: keepPreviousData,
    retry: (count, err) => !(err instanceof ApiError && err.status < 500) && count < 2,
  });
}

function invalidateView(qc: ReturnType<typeof useQueryClient>, id?: string) {
  void qc.invalidateQueries({ queryKey: viewsKey, exact: true });
  if (id) {
    void qc.invalidateQueries({ queryKey: viewKey(id) });
    void qc.invalidateQueries({ queryKey: runKey(id) });
  }
}

export function useCreateView() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (def: ViewDefinition) => send<SavedView>("/views", "POST", def).then((v) => v!),
    onSuccess: (v) => invalidateView(qc, v.id),
  });
}

export function useUpdateView() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, ...patch }: Partial<ViewDefinition> & { id: string }) =>
      send<SavedView>(`/views/${encodeURIComponent(id)}`, "PATCH", patch).then((v) => v!),
    onSuccess: (v) => invalidateView(qc, v.id),
  });
}

export function useDeleteView() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => send(`/views/${encodeURIComponent(id)}`, "DELETE"),
    onSuccess: (_, id) => {
      qc.removeQueries({ queryKey: viewKey(id) });
      qc.removeQueries({ queryKey: runKey(id) });
      void qc.invalidateQueries({ queryKey: viewsKey, exact: true });
      void qc.invalidateQueries({ queryKey: ["library", "favorites"] });
    },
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

export function useShareView() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, ...req }: ViewShareRequest & { id: string }) =>
      send<ViewShare>(`/views/${encodeURIComponent(id)}/shares`, "POST", req).then((s) => s!),
    onSuccess: (_, { id }) => void qc.invalidateQueries({ queryKey: sharesKey(id) }),
  });
}

export function useRevokeViewShare() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, shareId }: { id: string; shareId: string }) =>
      send(`/views/${encodeURIComponent(id)}/shares/${encodeURIComponent(shareId)}`, "DELETE"),
    onSuccess: (_, { id }) => void qc.invalidateQueries({ queryKey: sharesKey(id) }),
  });
}
