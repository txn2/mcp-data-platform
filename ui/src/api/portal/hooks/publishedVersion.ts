import { useMutation } from "@tanstack/react-query";
import { apiFetch } from "../client";
import type { AssetResponse } from "../types";
import { useApplyAsset } from "./assetMarks";

/**
 * An asset's published version (#2510): the version its readers (viewer
 * shares, persona shares, a collection's shares, share links) are served while
 * the owner and editors keep working on newer ones.
 *
 * The owner, an editor and an administrator publish; a viewer is answered
 * 403, a version the asset does not keep 400, and an asset in a released
 * application 409 (its release's version is served instead). Each route
 * answers with the asset as it now reads, which replaces the cached copy, and
 * marks the status history stale: publishing is recorded there, and may set
 * the status to Published.
 */

const path = (id: string) => `/assets/${encodeURIComponent(id)}/published-version`;

/** Publishes one version of an asset. */
export function usePublishVersion() {
  const apply = useApplyAsset();
  return useMutation({
    mutationFn: ({ id, version }: { id: string; version: number }) =>
      apiFetch<AssetResponse>(path(id), { method: "PUT", body: JSON.stringify({ version }) }),
    onSuccess: (asset, { id }) => apply(asset, id),
  });
}

/** Publishes an asset's newest version. */
export function usePublishLatest() {
  const apply = useApplyAsset();
  return useMutation({
    mutationFn: (id: string) => apiFetch<AssetResponse>(`${path(id)}/latest`, { method: "POST" }),
    onSuccess: (asset, id) => apply(asset, id),
  });
}

/** Stops pinning: readers see each new version as soon as it is saved. */
export function useStopPinning() {
  const apply = useApplyAsset();
  return useMutation({
    mutationFn: (id: string) => apiFetch<AssetResponse>(path(id), { method: "DELETE" }),
    onSuccess: (asset, id) => apply(asset, id),
  });
}

/**
 * Whether a newer version than the published one exists: what an editor is
 * told beside the content, and what the menu offers Publish latest for.
 */
export function newerThanPublished(a: { current_version: number; published_version?: number; released_version?: number }): boolean {
  if ((a.released_version ?? 0) > 0) return false;
  const published = a.published_version ?? 0;
  return published > 0 && published < a.current_version;
}
