import { useState } from "react";

import { nameOf, type Access, type AccessRole } from "./access";
import { toast, type ToastMessage } from "./toast";

export interface AccessChanges {
  /** Settles once it is saved, or is refused with the reason. */
  onRole?: (a: Access, role: string) => Promise<unknown>;
  onRemove?: (a: Access) => Promise<unknown>;
  /** Gives back what was just removed. Without it, a removal cannot be undone from here. */
  onPutBack?: (a: Access) => Promise<unknown>;
}

const because = (e: unknown) => (e instanceof Error && e.message ? e.message : "The connection dropped.");

/** Runs changes to who has access, one for each person at a time, and says what came of each. */
export function useAccessChanges(roles: AccessRole[], { onRole, onRemove, onPutBack }: AccessChanges) {
  const [busy, setBusy] = useState<Record<string, string>>({});
  const [failure, setFailure] = useState("");
  const label = (role: string) => roles.find((r) => r.value === role)?.label ?? role;

  const run = async (a: Access, doing: string, work: () => Promise<unknown>, done: ToastMessage, refused: string) => {
    setFailure("");
    setBusy((b) => ({ ...b, [a.id]: doing }));
    try {
      await work();
      toast(done);
    } catch (e) {
      setFailure(`${refused} ${because(e)}`);
    } finally {
      setBusy(({ [a.id]: _done, ...rest }) => rest);
    }
  };

  const setRole = (a: Access, role: string, undo = true): Promise<void> => {
    const was = a.role;
    const back = () => void setRole({ ...a, role }, was, false);
    const now = a.you ? `You are ${label(role)} now` : `${nameOf(a)}: ${label(role)}`;
    return run(a, "Saving…", async () => onRole?.(a, role), { text: now, undo: undo && !a.you ? back : undefined }, `Not changed: ${nameOf(a)} ${a.you ? "are" : "is"} still ${label(was)}.`);
  };

  const putBack = (a: Access) => run(a, "Adding…", async () => onPutBack?.(a), { text: `${nameOf(a)} has access again` }, `${nameOf(a)} was not added again.`);

  /** Refuses with the reason, for the question that asked first to show. */
  const remove = async (a: Access) => {
    setFailure("");
    await onRemove?.(a);
    toast({ text: a.you ? "You have left" : `${nameOf(a)} removed`, undo: onPutBack && !a.you ? () => void putBack(a) : undefined });
  };

  return { busy, failure, setRole, remove, clear: () => setFailure("") };
}
