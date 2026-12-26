import { useState, type DragEvent, type HTMLAttributes } from "react";

import { placeOf, type Place, type Placed } from "./boardOrder";

/** Where a dragged thing would land, and whether it may. */
export interface Landing extends Place {
  refused?: boolean;
  /** Which one shows it, and with a line on which side of it. */
  mark?: { id: string; side: "above" | "below" | "into" };
}

const same = (a: Landing | null, b: Landing | null) => JSON.stringify(a) === JSON.stringify(b);

/** Dragging with a mouse. On a phone the page scrolls with the same movement, so there the menu moves things. */
export function useDrag(onDrop: (id: string, to: Place) => void) {
  const [id, setId] = useState<string | null>(null);
  const [over, setOver] = useState<Landing | null>(null);
  const end = () => {
    setId(null);
    setOver(null);
  };
  return {
    id,
    over,
    /** What is dragged. */
    source: (item: string): HTMLAttributes<HTMLElement> => ({
      draggable: true,
      onDragStart: (e) => {
        e.stopPropagation();
        e.dataTransfer.effectAllowed = "move";
        e.dataTransfer.setData("text/plain", item);
        setId(item);
      },
      onDragEnd: end,
    }),
    /** What it can be dropped on. `find` says where in it, or null where nothing can go. */
    target: (find: (e: DragEvent<HTMLElement>, dragged: string) => Landing | null): HTMLAttributes<HTMLElement> => ({
      onDragOver: (e) => {
        if (id === null) return;
        const to = find(e, id);
        if (to) e.preventDefault();
        if (!same(to, over)) setOver(to);
      },
      onDrop: (e) => {
        if (id === null) return;
        // Read here, not from `over`: a quick drop comes before `over` is set.
        const to = find(e, id);
        if (!to) return;
        e.preventDefault();
        onDrop(id, { in: to.in, before: to.before });
        end();
      },
    }),
  };
}

export type Drag = ReturnType<typeof useDrag>;

/** The first one whose middle is below the pointer, else the end of what is on screen. */
export function landingIn(e: DragEvent<HTMLElement>, items: Placed[], dragged: string, where: string): Landing {
  const shown = [...e.currentTarget.querySelectorAll<HTMLElement>("[data-item]")].filter((x) => x.dataset["item"] !== dragged);
  const next = shown.find((x) => {
    const r = x.getBoundingClientRect();
    return e.clientY < r.top + r.height / 2;
  });
  if (next) return { in: where, before: next.dataset["item"], mark: { id: next.dataset["item"]!, side: "above" } };
  const last = shown[shown.length - 1]?.dataset["item"];
  const others = items.filter((x) => x.id !== dragged);
  return { in: where, before: last && placeOf(others, last).before };
}

/** Before or after the one under the pointer, for things that stand alone in a column. */
export function landingBy(e: DragEvent<HTMLElement>, items: Placed[], dragged: string, id: string): Landing | null {
  if (id === dragged) return null;
  const r = e.currentTarget.getBoundingClientRect();
  return beside(items, dragged, id, e.clientY > r.top + r.height / 2);
}

export function beside(items: Placed[], dragged: string, id: string, below: boolean): Landing {
  const next = placeOf(items.filter((x) => x.id !== dragged), id);
  return below ? { ...next, mark: { id, side: "below" } } : { in: next.in, before: id, mark: { id, side: "above" } };
}
