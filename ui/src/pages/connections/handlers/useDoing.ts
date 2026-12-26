import { useState } from "react";

import { addHandler, changeHandler, deleteHandler, inputOf, orderHandlers, switchHandler, useHandlerChange, useHandlersAgain, type ConnectionHandler } from "@/api/admin/hooks/connectionHandlers";
import { newerVersion, toastWithUndo, type NewerVersion } from "@/api/changes";
import { toast } from "@/lib/toast";
import { sayCount } from "@/lib/values";
import { automationName, HANDLER_KINDS } from "./words";

const place = (at: number, count: number) => (at === 0 ? "first" : at === count - 1 ? "last" : `in position ${at + 1} of ${count}`);

/** Makes a deleted handler again, with the values it had. */
async function putBack(h: ConnectionHandler) {
  const made = await addHandler(h.script_id, inputOf(h));
  return h.enabled ? made : switchHandler(made.handler, false);
}

/** What can be done with the handlers of a connection. Each says what happened, with Undo where there is one. */
export function useHandlerDoing(connection: string) {
  const { mutate, isPending } = useHandlerChange();
  const again = useHandlersAgain();
  const [on, setOn] = useState("");
  const kind = (h: ConnectionHandler) => HANDLER_KINDS[h.kind].one;

  /** Undo puts back what was there, and the handlers are read again. */
  const run = (id: string, change: () => Promise<unknown>, { said, failed, undo, then, caught }: { said: string; failed: string; undo?: () => Promise<unknown>; then?: () => void; /** True when it says itself why it failed. */ caught?: (error: Error) => boolean }) => {
    setOn(id);
    mutate(change, {
      onSuccess: () => { then?.(); toastWithUndo(said, undo, () => void again()); },
      onError: (e) => { if (!caught?.(e)) toast({ text: `${failed} ${e.message}` }); },
    });
  };

  return {
    /** The one that is being changed. */
    busy: isPending ? on : "",
    turn: (h: ConnectionHandler, to: boolean) => run(h.handler, () => switchHandler(h.handler, to), { said: `The ${kind(h)} was turned ${to ? "on" : "off"}`, failed: `The ${kind(h)} could not be turned ${to ? "on" : "off"}.`, undo: () => switchHandler(h.handler, !to) }),
    move: (all: ConnectionHandler[], from: number, by: -1 | 1) => {
      const ids = all.map((h) => h.handler);
      const next = [...ids];
      const to = from + by;
      next.splice(to, 0, ...next.splice(from, 1));
      run(ids[from]!, () => orderHandlers(connection, next), { said: `“${automationName(all[from]!)}” now runs ${place(to, ids.length)}`, failed: "The order could not be changed.", undo: () => orderHandlers(connection, ids) });
    },
    remove: (h: ConnectionHandler, then: () => void) => run(h.handler, () => deleteHandler(h.handler), { said: `The ${kind(h)} was deleted`, failed: `The ${kind(h)} could not be deleted.`, undo: () => putBack(h), then }),
    /** Approves the version that the reader was shown. A newer one is not approved, and given to `onNewer`. */
    approve: (h: ConnectionHandler, version: number, { then, onNewer }: { then: () => void; onNewer: (newer: NewerVersion) => void }) => run(h.handler, () => changeHandler(h.handler, { approve: true, version }, h.version), {
      said: `Version ${sayCount(version)} was approved. It is used from the next call.`, failed: "The version could not be approved.", then,
      caught: (e) => {
        const newer = newerVersion(e);
        if (newer) onNewer(newer);
        return newer !== null;
      },
    }),
  };
}

export type HandlerDoing = ReturnType<typeof useHandlerDoing>;
