import { useQueryClient } from "@tanstack/react-query";

import { againAssets, changeAssets, takeBack, type AssetBulk, type AssetRow } from "@/api/portal/hooks/assetList";
import type { Nouns } from "@/lib/list";
import { useChangeMany, type Partly } from "./partly";

export const ASSETS: Nouns = ["asset", "assets"];

/** The window that is open over a list of assets, and what it is about. */
export interface AssetDoing {
  what: "tags" | "untag" | "collection" | "project" | "status" | "outdated" | "share" | "owner" | "trash";
  items: AssetRow[];
}

/** Only the owner shares and deletes. An administrator who looks at everybody's may too. */
export const mayGive = (a: AssetRow, admin = false) => admin || a.permission === "owner";

/** Changes assets, and says what came of it. */
export function useApply(items: AssetRow[], onDone: (applied: string[], left: Partly<AssetRow> | null) => void) {
  const qc = useQueryClient();
  return useChangeMany<AssetRow, AssetBulk>(items, {
    nouns: ASSETS,
    after: () => againAssets(qc),
    onDone,
    send: async (ids, change) => {
      const done = await changeAssets(ids, change);
      return { applied: done.applied, skipped: done.skipped.map(({ asset_id, reason }) => ({ id: asset_id, reason })), undo: takeBack(done, change) };
    },
  });
}
