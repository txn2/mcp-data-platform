import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { apiFetch as adminFetch, BASE_URL as ADMIN_URL } from "@/api/admin/client";
import { basedOn } from "@/api/changes";
import { apiFetch, BASE_URL } from "../client";
import type { Asset, AssetMarkEvent, AssetResponse, AssetVersion, PaginatedResponse } from "../types";
import { againAssets } from "./assetList";
import { useApplyAsset } from "./assetMarks";

// The page of one asset (#3363 to #3365). An administrator reads everybody's
// assets through the administrators' routes, and changes them through the same
// ones as their owner.

const part = (id: string) => `/assets/${encodeURIComponent(id)}`;
const readKey = (id: string, admin: boolean) => (admin ? ["asset", id, "admin"] : ["asset", id]);
const read = <T>(admin: boolean, path: string) => (admin ? adminFetch<T>(path) : apiFetch<T>(path));

export const contentUrlOfAsset = (id: string, admin: boolean) => `${admin ? ADMIN_URL : BASE_URL}${part(id)}/content`;

/** The picture is made soon after a change, so the page asks again until it is there. */
const PICTURE_MS = 3_000;

export function useOneAsset(id: string, admin: boolean, waits: (asset: Asset) => boolean = () => false) {
  return useQuery({
    queryKey: readKey(id, admin),
    queryFn: () => read<Asset & Partial<AssetResponse>>(admin, part(id)),
    refetchInterval: ({ state }) => (state.data && waits(state.data) ? PICTURE_MS : false),
  });
}

export function useVersionsOf(id: string, admin: boolean, enabled: boolean) {
  return useQuery({
    queryKey: ["asset-versions", id, admin],
    queryFn: () => read<PaginatedResponse<AssetVersion>>(admin, `${part(id)}/versions?limit=200`).then((r) => r.data),
    enabled,
  });
}

/** Reads again whatever a change to the asset may have touched. */
export function againAsset(qc: QueryClient, id: string) {
  againAssets(qc);
  for (const key of ["asset-content", "asset-versions", "version-content", "asset-mark-history", "uses", "asset-links"]) void qc.invalidateQueries({ queryKey: [key, id] });
  void qc.invalidateQueries({ queryKey: ["uses"] });
}

/** The words of a version go in a header, which takes only Latin letters as they are. */
const spelled = (text: string) => (/^[\x20-\x7e]*$/.test(text) ? text : `UTF-8''${encodeURIComponent(text)}`);

export interface TextSaved {
  text: string;
  why: string;
  /** The version the text was read from. Left out to save over whatever is there. */
  from?: number;
}

export function useSaveText(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ text, why, from }: TextSaved) =>
      apiFetch(`${part(id)}/content`, {
        method: "PUT",
        headers: { "Content-Type": "text/plain", ...basedOn(from), ...(why.trim() && { "X-Change-Summary": spelled(why.trim()) }) },
        body: text,
      }),
    onSuccess: () => againAsset(qc, id),
  });
}

export interface AssetAbout {
  name: string;
  description: string;
  tags: string[];
}

export function useSaveAbout(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ about, from }: { about: AssetAbout; from?: string }) => apiFetch(part(id), { method: "PUT", headers: basedOn(from), body: JSON.stringify(about) }),
    onSuccess: () => againAsset(qc, id),
  });
}

/** How many versions are kept: null for the platform's own number, 0 for all. */
export function useKeepVersions(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (keep: number | null) => apiFetch(part(id), { method: "PUT", body: JSON.stringify({ max_versions: keep }) }),
    onSuccess: () => againAsset(qc, id),
  });
}

/** What a number of versions to keep would delete. Without a number, the platform's own. */
export function useKeepPreview(id: string, keep: number | null, enabled = true) {
  return useQuery({
    queryKey: ["asset-versions", id, "keep", keep],
    queryFn: () => apiFetch<{ keep: number; deletes: number }>(`${part(id)}/versions/keep-preview${keep === null ? "" : `?keep=${keep}`}`),
    enabled,
  });
}

export function useRestoreVersion(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (version: number) => apiFetch(`${part(id)}/versions/${version}/revert`, { method: "POST" }),
    onSuccess: () => againAsset(qc, id),
  });
}

/** Which version readers see: one of them, or null for always the newest. */
export function useReadersSee(id: string) {
  const apply = useApplyAsset();
  const path = `${part(id)}/published-version`;
  return useMutation({
    mutationFn: (version: number | null) => (version === null ? apiFetch<AssetResponse>(path, { method: "DELETE" }) : apiFetch<AssetResponse>(path, { method: "PUT", body: JSON.stringify({ version }) })),
    onSuccess: (asset) => apply(asset, id),
  });
}

export function useSaveCopy(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (name: string) => apiFetch<Asset>(`${part(id)}/copy`, { method: "POST", body: JSON.stringify({ name }) }),
    onSuccess: () => againAssets(qc),
  });
}

/** Every change to its status and its verification, the newest first. */
export function useMarkHistory(id: string) {
  return useQuery({
    queryKey: ["asset-mark-history", id],
    queryFn: () => apiFetch<{ events: AssetMarkEvent[] }>(`${part(id)}/status/history`).then((r) => r.events ?? []),
  });
}
