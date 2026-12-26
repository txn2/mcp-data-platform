import { useState } from "react";

import type { Share, SharePermission } from "@/api/portal/types";
import { toast, type ToastMessage } from "@/lib/toast";
import { named, recipientKey, recipientOf, removedText } from "./model";
import type { ShareData } from "./useShareData";

/** because is what the server said when it refused. */
export const because = (e: unknown): string => (e instanceof Error && e.message ? e.message : "The connection was lost.");

/**
 * removeAll revokes every grant of the item to one recipient, where older
 * versions made several (#2947), and answers what is left to them.
 */
async function removeAll(data: ShareData, share: Share) {
  const others = data.shares.filter((s) => !s.revoked && s.id !== share.id && s.mine !== false && named(s) && recipientKey(s) === recipientKey(share));
  for (const s of others) await data.revoke(s.id);
  return data.revoke(share.id);
}

/** usePeopleChanges changes and removes one person's access at a time, and says what came of it. */
export function usePeopleChanges(data: ShareData) {
  const [busy, setBusy] = useState<Record<string, string>>({});
  const [failure, setFailure] = useState("");

  async function run(share: Share, work: () => Promise<ToastMessage>) {
    const key = recipientKey(share);
    setFailure("");
    setBusy((b) => ({ ...b, [key]: "Saving…" }));
    try {
      toast(await work());
    } catch (e) {
      setFailure(because(e));
    } finally {
      setBusy(({ [key]: _done, ...rest }) => rest);
    }
  }

  const onRole = (share: Share, permission: SharePermission, name: string, undo = true): void =>
    void run(share, async () => {
      await data.setPermission(share.id, permission);
      const back = () => onRole({ ...share, permission }, share.permission, name, false);
      return { text: `${name} can now ${permission === "editor" ? "edit" : "view"}`, undo: undo ? back : undefined };
    });

  const putBack = (share: Share, name: string) =>
    void run(share, async () => {
      await data.grant({
        ...(share.shared_with_persona ? { shared_with_persona: share.shared_with_persona } : { shared_with_email: recipientOf(share) }),
        permission: share.permission,
        notify: false,
      });
      return { text: `${name} has access again` };
    });

  const onRemove = (share: Share, name: string): void =>
    void run(share, async () => ({ text: removedText(name, await removeAll(data, share)), undo: () => putBack(share, name) }));

  return { busy, failure, onRole: (share: Share, permission: SharePermission, name: string) => onRole(share, permission, name), onRemove };
}
