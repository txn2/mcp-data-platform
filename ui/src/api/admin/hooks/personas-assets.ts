import {
  useQuery,
  useInfiniteQuery,
  useMutation,
  useQueries,
  useQueryClient,
  keepPreviousData,
} from "@tanstack/react-query";
import { apiFetch, apiFetchRaw } from "../client";
import type {
  PersonaListResponse,
  PersonaDetail,
  PersonaCreateRequest,
  PersonaTestAccessRequest,
  PersonaTestAccessResult,
  APIRouteConnectionList,
  EffectiveAccess,
  AdminAssetListResponse,
} from "../types";
import type { Asset, AssetVersion, PaginatedResponse } from "@/api/portal/types";
import {
  ASSET_PAGE_SIZE,
  assetKey,
  nextOffset,
  useInfiniteResult,
  type AssetContentShape,
  type InfiniteAssetsResult,
} from "@/api/portal/hooks/assets";
import { contentLoad } from "@/components/renderers/registry";
import { fetchContentText } from "@/lib/contentFetch";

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

export function usePersonaDetail(name: string | null) {
  return useQuery({
    queryKey: ["personas", name],
    queryFn: () => apiFetch<PersonaDetail>(`/personas/${name}`),
    enabled: !!name,
  });
}

export function useCreatePersona() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (req: PersonaCreateRequest) =>
      apiFetch<PersonaDetail>("/personas", {
        method: "POST",
        body: JSON.stringify(req),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["personas"] });
    },
  });
}

export function useUpdatePersona() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ name, ...body }: PersonaCreateRequest) =>
      apiFetch<PersonaDetail>(`/personas/${name}`, {
        method: "PUT",
        body: JSON.stringify(body),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["personas"] });
    },
  });
}

export function useDeletePersona() {
  const queryClient = useQueryClient();
  return useMutation({
    // confirm deletes although other objects still name the persona; the
    // server refuses with 409 without it while any do (#2257).
    mutationFn: ({ name, confirm = false }: { name: string; confirm?: boolean }) =>
      apiFetch(`/personas/${name}${confirm ? "?confirm=true" : ""}`, { method: "DELETE" }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["personas"] });
    },
  });
}

/**
 * What a persona reaches, evaluated by the server from the editor's unsaved
 * draft (#2257). The body is the create route's; the answer is recomputed
 * whenever the draft changes, so the summary follows every edit.
 */
export function useEffectiveAccess(draft: PersonaCreateRequest | null) {
  const body = draft ? JSON.stringify(draft) : "";
  return useQuery({
    queryKey: ["personas", "effective-access", body],
    queryFn: () =>
      apiFetch<EffectiveAccess>("/personas/effective-access", { method: "POST", body }),
    enabled: draft !== null,
    placeholderData: keepPreviousData,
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

// Preview a persona's allow/deny decision for a single tool name without
// editing persona rules. Returns matched pattern + source.
/**
 * usePersonasDeciding is which of the named personas have a rule that decides
 * about the tool (#3551): one that allows or denies it by name or pattern,
 * rather than leaving it to the default. names is undefined while any answer
 * is awaited; with no tool nothing is asked.
 */
export function usePersonasDeciding(toolName: string | null, personas: string[]) {
  return useQueries({
    queries: (toolName ? personas : []).map((persona) => ({
      queryKey: ["persona", "decides", persona, toolName],
      queryFn: () =>
        apiFetch<PersonaTestAccessResult>(`/personas/${encodeURIComponent(persona)}/test-access`, {
          method: "POST",
          body: JSON.stringify({ tool_name: toolName } as PersonaTestAccessRequest),
        }),
    })),
    combine: (answers) => ({
      names: answers.some((a) => a.isPending) ? undefined : personas.filter((_, i) => answers[i]?.data && answers[i].data.source !== "default"),
      failed: answers.some((a) => a.isError),
      retry: () => answers.forEach((a) => a.isError && void a.refetch()),
    }),
  });
}

export function useTestPersonaAccess() {
  return useMutation({
    mutationFn: ({
      persona,
      toolName,
    }: {
      persona: string;
      toolName: string;
    }) =>
      apiFetch<PersonaTestAccessResult>(
        `/personas/${encodeURIComponent(persona)}/test-access`,
        {
          method: "POST",
          body: JSON.stringify({ tool_name: toolName } as PersonaTestAccessRequest),
        },
      ),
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

export function useAdminAsset(id: string | null) {
  return useQuery({
    queryKey: ["admin", "asset", id],
    queryFn: () => apiFetch<Asset>(`/assets/${id}`),
    enabled: !!id,
  });
}

/**
 * The admin viewer's read of an asset's content, gated by the same registry
 * rule as the portal's (#1874): an inline family under its own limit is read,
 * anything else is refused or left to its renderer. A read that produces no
 * body fails with a ContentFetchError naming the status.
 */
export function useAdminAssetContent(id: string | null, asset?: AssetContentShape) {
  const fetches = asset != null && contentLoad(asset.content_type, asset.size_bytes, asset.name) === "fetch";
  return useQuery({
    queryKey: ["admin", "asset-content", id],
    queryFn: () => fetchContentText(() => apiFetchRaw(`/assets/${id}/content`)),
    enabled: !!id && fetches,
  });
}

export function useAdminUpdateAsset() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      id,
      ...body
    }: {
      id: string;
      name?: string;
      description?: string;
      tags?: string[];
      // null clears the per-asset retention override, returning the asset to
      // the deployment default; omitting the field leaves it as it is.
      max_versions?: number | null;
    }) =>
      apiFetch(`/assets/${id}`, {
        method: "PUT",
        body: JSON.stringify(body),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["admin", "assets"] });
      queryClient.invalidateQueries({ queryKey: ["admin", "asset"] });
    },
  });
}

export function useAdminDeleteAsset() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (id: string) =>
      apiFetch(`/assets/${id}`, { method: "DELETE" }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["admin", "assets"] });
    },
  });
}

export function useAdminUpdateAssetContent() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ id, content, changeSummary }: { id: string; content: string; changeSummary?: string }) => {
      const headers: Record<string, string> = { "Content-Type": "text/plain" };
      if (changeSummary) headers["X-Change-Summary"] = changeSummary;
      return apiFetch(`/assets/${id}/content`, {
        method: "PUT",
        headers,
        body: content,
      });
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["admin", "asset-content"] });
      queryClient.invalidateQueries({ queryKey: ["admin", "asset"] });
      queryClient.invalidateQueries({ queryKey: ["admin", "assets"] });
      queryClient.invalidateQueries({ queryKey: ["admin", "asset-versions"] });
    },
  });
}

export function useAdminAssetVersions(assetId: string | null) {
  return useQuery({
    queryKey: ["admin", "asset-versions", assetId],
    queryFn: () =>
      apiFetch<PaginatedResponse<AssetVersion>>(
        `/assets/${assetId}/versions`,
      ),
    enabled: !!assetId,
  });
}

export function useAdminVersionContent(assetId: string | null, version: number) {
  return useQuery({
    queryKey: ["admin", "version-content", assetId, version],
    queryFn: async () => {
      const res = await apiFetchRaw(
        `/assets/${assetId}/versions/${version}/content`,
      );
      if (!res.ok) throw new Error("Failed to fetch version content");
      return res.text();
    },
    enabled: !!assetId && version > 0,
  });
}

export function useAdminRevertVersion() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ assetId, version }: { assetId: string; version: number }) =>
      apiFetch(`/assets/${assetId}/versions/${version}/revert`, {
        method: "POST",
      }),
    onSuccess: (_data, { assetId }) => {
      queryClient.invalidateQueries({ queryKey: ["admin", "asset", assetId] });
      queryClient.invalidateQueries({ queryKey: ["admin", "asset-content", assetId] });
      queryClient.invalidateQueries({ queryKey: ["admin", "asset-versions", assetId] });
      queryClient.invalidateQueries({ queryKey: ["admin", "assets"] });
    },
  });
}
