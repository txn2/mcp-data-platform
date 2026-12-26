import { useRef, useState } from "react";

import { EMAIL_CATEGORIES, useSetNotificationPrefs, type EmailCategory, type NotificationMode, type NotificationPrefs } from "@/api/portal/hooks/notifications";
import { toast } from "@/lib/toast";
import { useLatest } from "@/lib/useLatest";
import { allSet, modeWord, sharedMode } from "./kinds";
import { afterAnswer, useSaves } from "./saves";

export const ALL = "all";
export type Row = EmailCategory | typeof ALL;

/** Which emails the person gets. A choice shows at once, and the saved one comes back when it could not be saved. */
export function useEmailChoices(prefs: NotificationPrefs) {
  const change = useSetNotificationPrefs();
  const { saves, run, forget } = useSaves();
  const stored = useLatest(prefs.categories);
  const turns = useRef(0);
  const [wanted, setWanted] = useState<Partial<Record<EmailCategory, { mode: NotificationMode; turn: number }>>>({});
  const modes = Object.fromEntries(EMAIL_CATEGORIES.map((c) => [c, wanted[c]?.mode ?? prefs.categories[c]])) as NotificationPrefs["categories"];

  const send = (next: Partial<NotificationPrefs["categories"]>) => {
    const turn = ++turns.current;
    const asked = Object.entries(next).map(([c, mode]) => [c, { mode, turn }]);
    setWanted((w) => ({ ...w, ...(Object.fromEntries(asked) as typeof w) }));
    const settled = () => setWanted((w) => Object.fromEntries(Object.entries(w).filter(([, v]) => v.turn !== turn)));
    return change.mutateAsync({ categories: next }).finally(() => afterAnswer(settled));
  };
  const sendAll = (next: NotificationPrefs["categories"], saved?: () => void) => {
    forget([...EMAIL_CATEGORIES]);
    run(ALL, send(next), () => modeWord(sharedMode(stored.current)), saved);
  };
  const choose = (row: Row, mode: NotificationMode) => {
    if (row !== ALL) {
      if (modes[row] !== mode) run(row, send({ [row]: mode }), () => modeWord(stored.current[row]));
      return;
    }
    const before = modes;
    // Eleven choices are gone with one press, so they can be brought back.
    if (sharedMode(before) !== mode) sendAll(allSet(mode), () => toast({ text: `All notifications: ${modeWord(mode)!.toLowerCase()}`, undo: () => sendAll(before) }));
  };
  return { modes, saves, choose, modeOf: (row: Row) => (row === ALL ? sharedMode(modes) : modes[row]) };
}
