import { useRef, useState } from "react";

// The tasks of a Markdown text (#3731): which one a box stands for, and saving
// the text when a box is pressed.

interface Node {
  tagName?: string;
  properties?: { className?: unknown };
  position?: { start: { offset?: number } };
  children?: Node[];
}

const isTask = (n: Node) => n.tagName === "li" && Array.isArray(n.properties?.className) && n.properties.className.includes("task-list-item");
const boxOf = (item: Node) => item.children?.flatMap((c) => (c.tagName === "p" ? (c.children ?? []) : [c])).find((c) => c.tagName === "input");

/** Gives the box of each task the place of its list item in the text. Markdown says where an item starts, and of its box nothing. */
export function rehypeTaskPlaces() {
  return function place(node: Node) {
    const box = isTask(node) ? boxOf(node) : undefined;
    if (box) box.position = node.position;
    node.children?.forEach(place);
  };
}

const TASK = /^((?:[-*+]|\d{1,9}[.)])\s+)\[[\sxX]\]/;

/** The text with the task whose list item starts at `at` done or open. It stays as long as it was, so the places of the others stay too. */
export function withTask(text: string, at: number, on: boolean): string {
  const start = TASK.exec(text.slice(at))?.[1];
  if (start === undefined) return text;
  const box = at + start.length;
  return `${text.slice(0, box)}[${on ? "x" : " "}]${text.slice(box + 3)}`;
}

/** A text as the server has it. */
export interface Saved<V> {
  text: string;
  version: V;
}

interface Press {
  at: number;
  on: boolean;
}

interface Held<V> {
  /** What the last save was answered with: the next one starts from it. */
  last: Saved<V>;
  /** What was replaced here. A page that was read before the save still has one of them. */
  over: Saved<V>[];
  /** Not saved yet, or being saved. */
  pressed: Press[];
}

const after = (text: string, pressed: Press[]) => pressed.reduce((t, p) => withTask(t, p.at, p.on), text);

/**
 * Saves a text when its tasks are pressed, one save after the other: each
 * starts from the answer to the one before, so none is taken for a change by
 * somebody else. What is pressed meanwhile goes with the next.
 */
export function usePressedTasks<V>(given: Saved<V>, save: (text: string, version: V) => Promise<Saved<V>>, refused: (error: unknown) => void) {
  const [held, setHeld] = useState<Held<V> | null>(null);
  const newest = useRef(held);
  const hold = (next: Held<V>) => {
    newest.current = next;
    setHeld(next);
  };
  const nowOf = (h: Held<V> | null) => (h && (h.pressed.length > 0 || h.over.some((o) => o.version === given.version && o.text === given.text)) ? h.last : given);

  const saveAll = async () => {
    for (let h = newest.current!; h.pressed.length > 0; h = newest.current!) {
      const text = after(h.last.text, h.pressed);
      const last = text === h.last.text ? h.last : await save(text, h.last.version);
      hold({ last, over: [...h.over, h.last], pressed: newest.current!.pressed.slice(h.pressed.length) });
    }
  };
  const press = (at: number, on: boolean) => {
    const was = newest.current;
    const waiting = was?.pressed ?? [];
    hold({ last: nowOf(was), over: was?.over ?? [], pressed: [...waiting, { at, on }] });
    if (waiting.length > 0) return;
    saveAll().catch((error: unknown) => {
      hold({ ...newest.current!, pressed: [] });
      refused(error);
    });
  };
  const now = nowOf(held);
  return {
    /** The text with what is pressed, also before that is saved. */
    text: after(now.text, held?.pressed ?? []),
    version: now.version,
    saving: held !== null && held.pressed.length > 0,
    press,
    /** The text was saved in another way: the next press starts from that. */
    saved: (last: Saved<V>) => hold({ last, over: [...(newest.current?.over ?? []), nowOf(newest.current)], pressed: [] }),
  };
}
