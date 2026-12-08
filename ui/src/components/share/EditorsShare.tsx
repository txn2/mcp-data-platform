import { Info } from "lucide-react";
import { useAssetSharing, useSetEditorsShare } from "@/api/portal/hooks";
import type { AssetSharing } from "@/api/portal/types";
import type { ShareKind } from "./useShareData";
import { usePerson } from "./PeopleWithAccess";

// Editors sharing an asset (#2940): they add people and groups who can view
// it, unless its owner turns that off.

/** What the dialog's reader may do: share as the owner, add viewers as an editor, or neither. */
export type ShareRole = AssetSharing["role"];

/** useShareRole is the reader's role on the item; undefined while it is read. Every item but an asset is shared by its owner alone. */
export function useShareRole(kind: ShareKind, id: string): { role: ShareRole | undefined; sharing: AssetSharing | undefined } {
  const q = useAssetSharing(kind === "asset" ? id : "");
  if (kind !== "asset") return { role: "owner", sharing: undefined };
  // A read that failed leaves the server to refuse what the reader may not do.
  return { role: q.isLoading ? undefined : (q.data?.role ?? "owner"), sharing: q.data };
}

/** EditorsShareSetting is the owner's switch; on is undefined where there is none. */
export function EditorsShareSetting({ assetId, on, onFail }: { assetId: string; on: boolean | undefined; onFail: (err: unknown) => void }) {
  const set = useSetEditorsShare(assetId);
  if (on === undefined) return null;
  return (
    <label className="flex items-start gap-2.5">
      <input type="checkbox" className="mt-1" checked={on} disabled={set.isPending} onChange={(e) => set.mutate(e.target.checked, { onError: onFail })} />
      <span>
        <span className="block text-sm font-medium">Editors can share</span>
        <span className="block text-xs text-muted-foreground">People who can edit this can add others, who can view it.</span>
      </span>
    </label>
  );
}

/** OwnerShares is what an editor reads when only the owner shares the item. */
export function OwnerShares({ ownerEmail = "" }: { ownerEmail?: string }) {
  const name = usePerson(ownerEmail).name || ownerEmail;
  return (
    <div className="flex gap-2.5 rounded-[10px] bg-primary/10 px-3.5 py-3 text-[13px]" data-testid="owner-shares">
      <Info className="mt-0.5 size-[18px] shrink-0 text-primary" />
      <span>{name} shares this one. Ask them to add people.</span>
    </div>
  );
}

/** EditorAdds is what an editor adding people reads. */
export function EditorAdds({ ownerEmail }: { ownerEmail: string }) {
  const name = usePerson(ownerEmail).name || ownerEmail;
  return <p className="mt-1.5 text-[13px] text-muted-foreground">People you add can view it. {name} decides who can edit.</p>;
}
