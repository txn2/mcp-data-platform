import { useEffect, useRef, useState, type ReactNode, type RefObject } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { undoChange, type UndoTicket } from "@/api/changes";
import { accessAnsweredBefore } from "@/api/portal/hooks/accessRequests";
import { overtakenBy, useConversationsChanged } from "@/api/portal/hooks/conversations";
import { answeredBefore } from "@/api/portal/hooks/requests";
import { refreshWaiting, type WaitingEntry } from "@/api/portal/hooks/waiting";
import { sayWhen } from "@/lib/values";

/** What became of a row. It stays where it was, with this in place of its buttons. */
export interface Done {
  text: string;
  undo?: () => Promise<unknown>;
  /** Somebody else did it. */
  other?: boolean;
}

/** What somebody else did first, in a sentence, with what they wrote. */
export interface First {
  text: string;
  said?: string;
}

/** What each kind of row is given. */
export interface RowProps {
  entry: WaitingEntry;
  /** Who it comes from, by name. */
  who: string;
  /** Their first name, for a label. */
  first: string;
  nameOf: (email: string) => string;
  title: RefObject<HTMLElement | null>;
  /** What makes it somebody's (#3710), after the buttons that answer it. */
  holder?: ReactNode;
  onDone: (done: Done) => void;
  /** Something is open or typed in it, so the row stays even when somebody else answers. */
  onHold: (holds: boolean) => void;
  onConversation: (id: string) => void;
  onNavigate: (path: string) => void;
}

const DID = { approved: "approved", denied: "declined", declined: "declined", withdrawn: "withdrew", expired: "" } as const;

/** Who answered first, when that is why an answer was refused. */
function firstOf(error: unknown, nameOf: RowProps["nameOf"]): (First & { newest?: string }) | null {
  const wrote = overtakenBy(error);
  if (wrote) return { text: `${nameOf(wrote.by)} ${wrote.said ? "wrote" : "changed this"} first, ${sayWhen(new Date(wrote.at))}.`, said: wrote.said, newest: wrote.newest };
  const before = answeredBefore(error) ?? accessAnsweredBefore(error);
  if (!before) return null;
  const did = DID[before.status as keyof typeof DID];
  if (!did) return { text: "This request has expired." };
  if (did === "withdrew") return { text: `It was withdrawn ${sayWhen(new Date(before.at))}.` };
  return { text: `${nameOf(before.by)} ${did} this first, ${sayWhen(new Date(before.at))}.`, said: "note" in before ? before.note : undefined };
}

export type Run = (what: string, work: () => Promise<Done | void>, typed?: boolean) => Promise<void>;

/** Saving one row. The others, and what is typed in them, stay as they are. */
export function useAnswer({ entry, nameOf, onDone }: Pick<RowProps, "entry" | "nameOf" | "onDone">) {
  const qc = useQueryClient();
  const [busy, setBusy] = useState("");
  const [failure, setFailure] = useState("");
  const [first, setFirst] = useState<First | null>(null);
  // The newest message the reader has seen: the row's, or the one a refusal showed.
  const [seen, setSeen] = useState({ of: "", newest: "" });
  const shown = entry.conversation?.newest ?? "";
  const after = (seen.of === shown && seen.newest) || shown || undefined;
  const changed = useConversationsChanged();

  const refused = (error: unknown, typed: boolean) => {
    const by = firstOf(error, nameOf);
    if (!by) return setFailure(error instanceof Error ? error.message : "The connection was lost.");
    if (by.newest) setSeen({ of: shown, newest: by.newest });
    if (typed || by.newest) setFirst(by);
    else onDone({ text: by.text, other: true });
  };
  const run: Run = async (what, work, typed = false) => {
    if (busy) return;
    setBusy(what);
    setFailure("");
    try {
      const done = await work();
      setFirst(null);
      if (done) onDone(done);
      if (entry.conversation) changed();
      refreshWaiting(qc);
    } catch (e) {
      refused(e, typed);
    } finally {
      setBusy("");
    }
  };
  const clear = () => {
    setFailure("");
    setFirst(null);
  };
  /** Something of the reader's own is the newest now. */
  const wrote = (event: string) => setSeen({ of: shown, newest: event });
  return { busy, failure, first, after, run, clear, wrote };
}

export const undoOf = (ticket: UndoTicket | undefined) => ticket && (() => undoChange(ticket));

/** The cursor goes to the row's title when what it was on is gone. */
export function useCursorHome(title: RefObject<HTMLElement | null>, state: unknown) {
  const was = useRef(state);
  useEffect(() => {
    if (was.current === state) return;
    was.current = state;
    if (document.activeElement === document.body) title.current?.focus({ preventScroll: true });
  }, [state, title]);
}
