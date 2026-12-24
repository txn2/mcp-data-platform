import { useAssetSharing } from "@/api/portal/hooks";
import type { AssetSharing } from "@/api/portal/types";
import type { ShareKind } from "./useShareData";

/** What the dialog's reader may do: share as the owner, add viewers as an editor (#2940), or neither. */
export type ShareRole = AssetSharing["role"];

/** useShareRole is the reader's role on the item; undefined while it is read. Every item but an asset is shared by its owner alone. */
export function useShareRole(kind: ShareKind, id: string): { role: ShareRole | undefined; sharing: AssetSharing | undefined } {
  const q = useAssetSharing(kind === "asset" ? id : "");
  if (kind !== "asset") return { role: "owner", sharing: undefined };
  // A read that failed leaves the server to refuse what the reader may not do.
  return { role: q.isLoading ? undefined : (q.data?.role ?? "owner"), sharing: q.data };
}
