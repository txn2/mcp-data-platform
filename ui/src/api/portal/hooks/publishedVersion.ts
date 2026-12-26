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

/**
 * Publishes an asset's newest version, which must be the one on the screen:
 * a share may be open to people without an account, so a version that was
 * saved meanwhile is refused (`newerVersion`) and never published unseen.
 */
export function usePublishLatest() {
  const apply = useApplyAsset();
  return useMutation({
    mutationFn: ({ id, version }: { id: string; version: number }) => apiFetch<AssetResponse>(`${path(id)}/latest`, { method: "POST", body: JSON.stringify({ version }) }),
    onSuccess: (asset, { id }) => apply(asset, id),
  });
}
