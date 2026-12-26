import { useState, type ReactNode } from "react";

import { addHandler, readHandler, saveHandler, type HandlerSettings, type OfHandler } from "@/api/automations/of";
import { removeSchedule as removeHandler, useHandlerWork } from "@/api/automations/schedules";
import { toastWithUndo } from "@/api/changes";
import { useSavedFirst, type Difference } from "@/components/patterns/SavedFirst";
import { whyNot } from "../../words";

/** What each setting is called, and what it says, for the note that somebody else saved first. */
export type Said = [label: string, say: (h: OfHandler) => string][];

const differ = (parts: Said) => (was: OfHandler, theirs: OfHandler): Difference[] =>
  parts.filter(([, say]) => say(was) !== say(theirs)).map(([label, say]) => ({ label, theirs: say(theirs) || "None" }));

const ONCE = ["kind", "approve", "version"];
/** Nothing, as the kind of value that was sent. A setting that is left out would stay as it is. */
function nothingLike(value: unknown): unknown {
  if (Array.isArray(value)) return [];
  if (typeof value === "number") return 0;
  if (typeof value === "boolean") return false;
  return typeof value === "string" ? "" : {};
}

/** The settings that a save changed, as they were before it. */
export const backOf = (sent: HandlerSettings, was: OfHandler): HandlerSettings =>
  Object.fromEntries(Object.entries(sent).filter(([k]) => !ONCE.includes(k)).map(([k, v]) => [k, was[k as keyof OfHandler] ?? nothingLike(v)]));

interface Options {
  automation: string;
  /** The handler that is changed. */
  now?: OfHandler;
  parts: Said;
  onTheirs: (theirs: OfHandler) => void;
  onClose: () => void;
  /** Takes the refusal to approve a version that is not the newest any more. */
  onNewer?: (error: unknown) => boolean;
  /** What the toast says. */
  say: (saved: OfHandler) => string;
}

const NEW = { version: "" } as OfHandler;

/** Adds a handler or saves a changed one, says so, and offers the way back. */
export function useSaveHandler({ automation, now, parts, onTheirs, onClose, onNewer, say }: Options): { save: (settings: HandlerSettings) => void; busy: boolean; failure: string; clash: ReactNode } {
  const work = useHandlerWork<unknown>();
  const [failure, setFailure] = useState("");
  const first = useSavedFirst<OfHandler>({ start: now ?? NEW, read: () => readHandler(now!.handler), differ: differ(parts), onTheirs });
  const save = (settings: HandlerSettings) => {
    setFailure("");
    work.mutate(() => (now ? saveHandler(now.handler, first.based.version, settings) : addHandler(automation, settings)), {
      onSuccess: (done) => {
        const saved = done as OfHandler;
        const back = now ? () => saveHandler(saved.handler, saved.version, backOf(settings, first.based)) : () => removeHandler(saved.handler);
        toastWithUndo(say(saved), () => work.mutateAsync(back), () => undefined);
        onClose();
      },
      onError: async (err) => { if (!onNewer?.(err) && !(await first.caught(err))) setFailure(whyNot(err)); },
    });
  };
  return { save, busy: work.isPending, failure, clash: first.note };
}
