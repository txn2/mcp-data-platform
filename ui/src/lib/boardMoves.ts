import { useCallback, useRef, useState, type RefObject } from "react";

import { useFocusAfter } from "./boardFocus";
import { toast } from "./toast";
import { countAt, isThere, placeOf, put, type Place, type Placed } from "./boardOrder";

/** Says something that must be seen wherever the person is, with a way back. */
export type Notify = (text: string, undo?: () => void) => void;

/** The message at the foot of the portal. */
export const byToast: Notify = (text, undo) => toast({ text, undo });

export interface Move<A = unknown> {
  id: string;
  to: Place;
  /** What the question before the move was answered with. */
  answer?: A;
  /** It takes an earlier move back, and with it what was changed along with it. */
  undo?: true;
}

export interface Refusal {
  text: string;
  again?: () => void;
}

/** An error marked `final` would be the same again: "Try again" is not offered for it. */
export const isFinal = (error: unknown) => (error as { final?: boolean } | null)?.final === true;

export interface MoveWords {
  /** "Backlog, 2 of 5": where it stands, for the one who moved it. */
  at: (items: Placed[], id: string) => string;
  /** What comes before that place: "Moved to", "Now". */
  moved: string;
  /** What comes before it after the name: "is in", "is". */
  is: string;
  /** "It went back to Backlog." */
  back: (from: string) => string;
}

/** Where a move ends, said with the name of the column or section. */
export function wordsFor(columns: { id: string; title: string }[]): MoveWords {
  const titleOf = (id: string) => columns.find((c) => c.id === id)?.title ?? "its place";
  return {
    at: (items, id) => `${titleOf(items.find((x) => x.id === id)?.in ?? "")}, ${countAt(items, id)}`,
    moved: "Moved to",
    is: "is in",
    back: (from) => `It went back to ${titleOf(from)}.`,
  };
}

export interface MovesOptions<T, A> {
  box: RefObject<HTMLElement | null>;
  items: T[];
  nameOf: (id: string) => string;
  words: MoveWords;
  notify: Notify;
  /** Saves it. It resolves once `items` holds the new order, and rejects with an Error that says why not. */
  onMove?: (move: Move<A>) => Promise<unknown>;
  /** Asked before some moves. Null leaves the thing where it is. */
  ask?: (id: string, to: Place) => Promise<A | null> | undefined;
  /** Why nothing can be put there. */
  locked?: (where: string) => string | undefined;
  /** Brings a column, a section or a level into view. */
  onReveal?: (where: string) => void;
}

const short = (name: string) => (name.length > 48 ? `${name.slice(0, 46)}…` : name);
export const quoted = (name: string) => `“${short(name)}”`;

const why = (e: unknown) => (e instanceof Error && e.message ? e.message : "It could not be saved.");

const without = <V>(all: Record<string, V>, id: string): Record<string, V> => {
  const { [id]: _gone, ...rest } = all;
  return rest;
};

/** Whether the cursor is on the thing, or nowhere: then it may follow it. */
const isAt = (id: string) => {
  const at = document.activeElement;
  return !at || at === document.body || at.closest(`[data-item="${CSS.escape(id)}"]`) !== null;
};

const inView = (box: HTMLElement | null, id: string) => {
  const r = box?.querySelector(`[data-item="${CSS.escape(id)}"]`)?.getBoundingClientRect();
  return r !== undefined && r.bottom > 0 && r.top < innerHeight;
};

/**
 * Moving things in an order. A move is drawn at once, on top of the order the
 * page has, and is taken off again when it is saved or refused. A change that
 * arrives in between is therefore never lost, and a refused move goes back to
 * wherever its neighbours stand by then.
 */
export function useMoves<T extends Placed, A = unknown>(options: MovesOptions<T, A>) {
  const { items: base, box, nameOf, words, notify, onMove, ask, locked, onReveal } = options;
  const [moving, setMoving] = useState<{ id: string; to: Place }[]>([]);
  const [held, setHeld] = useState<{ id: string; to: Place } | null>(null);
  const [refused, setRefused] = useState<Record<string, Refusal>>({});
  const [said, setSaid] = useState({ text: "", n: 0 });
  const [last, setLast] = useState("");
  const focus = useFocusAfter(box);

  const saved = moving.reduce((list, m) => put(list, m.id, m.to), base);
  const items = held ? put(saved, held.id, held.to) : saved;
  // An answer that arrives later needs the order as it is by then.
  const now = useRef(saved);
  now.current = saved;

  const say = useCallback((text: string) => setSaid((s) => ({ text, n: s.n + 1 })), []);
  const dismiss = useCallback((id: string) => setRefused((all) => without(all, id)), []);
  const refuse = (id: string, refusal: Refusal) => {
    setRefused((all) => ({ ...all, [id]: refusal }));
    say(refusal.text);
  };

  const save = async (move: Move<A>, back: string) => {
    const { id, to } = move;
    const from = placeOf(now.current, id);
    const after = put(now.current, id, to);
    const place = words.at(after, id);
    const mine = { id, to };
    dismiss(id);
    setMoving((all) => [...all, mine]);
    setLast(id);
    onReveal?.(to.in);
    say(`${words.moved} ${place}`);
    focus(back);
    try {
      await onMove?.(move);
      setMoving((all) => all.filter((m) => m !== mine));
      if (!move.undo) notify(`${quoted(nameOf(id))} ${words.is} ${place}`, () => void save({ id, to: from, undo: true }, back));
    } catch (e) {
      const follow = isAt(id);
      setMoving((all) => all.filter((m) => m !== mine));
      refuse(id, { text: `${words.back(from.in)} ${why(e)}`, again: isFinal(e) ? undefined : () => void save(move, back) });
      if (follow) {
        onReveal?.(from.in);
        focus(back);
      }
      requestAnimationFrame(() => {
        if (!inView(box.current, id)) notify(`${quoted(nameOf(id))} went back. The reason stands on it.`);
      });
    }
  };

  /** Moves it, unless it is there already, the place is locked, or a question is not answered. */
  const move = async (id: string, to: Place, back: string) => {
    if (moving.some((m) => m.id === id)) return;
    const from = placeOf(now.current, id);
    focus(back);
    if (isThere(now.current, id, to)) {
      dismiss(id);
      say("It is where it was");
      return;
    }
    const lock = from.in === to.in ? undefined : locked?.(to.in);
    if (lock) {
      refuse(id, { text: `${words.back(from.in).replace("It went back to", "It stayed in")} ${lock}` });
      return;
    }
    const question = from.in === to.in ? undefined : ask?.(id, to);
    const answer = question ? await question : undefined;
    if (answer !== null) await save({ id, to, answer }, back);
  };

  return {
    items,
    said,
    say,
    last: held?.id ?? last,
    held: held?.id,
    refused,
    refuse,
    dismiss,
    focus,
    move,
    isSaving: (id: string) => moving.some((m) => m.id === id),
    /** Space on a handle: picks it up, or puts it down. */
    pick: (id: string, back: string) => {
      if (held?.id === id) {
        setHeld(null);
        void move(id, held.to, back);
      } else if (!moving.some((m) => m.id === id)) {
        setHeld({ id, to: placeOf(saved, id) });
        say(`Picked up. ${words.at(saved, id)}. Arrow keys move it, Space puts it down, Escape puts it back.`);
        focus(back);
      }
    },
    /** An arrow key while it is held. */
    step: (to: Place | undefined, back: string) => {
      if (!held) return;
      focus(back);
      if (!to) {
        say("It is at the end");
        return;
      }
      setHeld({ id: held.id, to });
      onReveal?.(to.in);
      const lock = to.in === placeOf(saved, held.id).in ? undefined : locked?.(to.in);
      say([words.at(put(saved, held.id, to), held.id), lock].filter(Boolean).join(". "));
    },
    putBack: (back?: string) => {
      setHeld(null);
      say("Put back");
      if (back) focus(back);
    },
  };
}

export type Moves<T extends Placed> = Omit<ReturnType<typeof useMoves<T>>, "items"> & { items: T[] };
