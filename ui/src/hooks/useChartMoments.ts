import { useEffect, useRef, useState, type KeyboardEvent, type MouseEvent, type PointerEvent } from "react";

const indexOf = (el: Element | null | undefined, within: Element): number | null => {
  const hit = el?.closest<HTMLElement>("[data-moment]");
  return hit && within.contains(hit) ? Number(hit.dataset["moment"]) : null;
};

interface Options {
  /** One for each moment. The chosen one stays chosen when others come and go. */
  keys: readonly string[];
  /** How many moments make a row, when up and down go to another row. */
  row?: number;
  /** Where the arrow keys begin. */
  start: number;
  /** Enter on the chosen moment. */
  onEnter?: (at: number) => void;
}

/**
 * Reading a chart one moment at a time: with the mouse by pointing, with a
 * finger by pressing or sliding, with the keyboard by the arrows. Pointing only
 * reads. Pressing chooses, and pressing the same one again goes back to all.
 */
export function useChartMoments({ keys, row, start, onEnter }: Options) {
  const [chosen, setChosen] = useState<string | null>(null);
  const [over, setOver] = useState<number | null>(null);
  const plot = useRef<HTMLDivElement>(null);
  const slide = useRef<{ x: number; moved: boolean } | null>(null);
  const slid = useRef(false);

  const found = chosen === null ? -1 : keys.indexOf(chosen);
  const at = found < 0 ? null : found;
  const last = keys.length - 1;
  const choose = (i: number | null) => setChosen(i === null ? null : keys[Math.max(0, Math.min(last, i))]!);

  // The moment pointed at can be gone when the numbers change under the pointer.
  useEffect(() => setOver(null), [keys.length]);

  const step = (by: number, bounded: boolean) => {
    if (at === null) return choose(start);
    if (bounded && (at + by < 0 || at + by > last)) return;
    choose(at + by);
  };
  const moves: Record<string, () => void> = {
    ArrowRight: () => step(1, false),
    ArrowLeft: () => step(-1, false),
    ArrowUp: () => step(row ? -row : 1, Boolean(row)),
    ArrowDown: () => step(row ?? -1, Boolean(row)),
    Home: () => choose(0),
    End: () => choose(last),
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.altKey || e.ctrlKey || e.metaKey || keys.length === 0) return;
    const move = moves[e.key];
    if (move) move();
    else if (at === null) return;
    else if (e.key === "Escape") choose(null);
    else if (e.key === "Enter") onEnter?.(at);
    else return;
    // Escape would also close a panel the chart stands in, and End scroll the page.
    e.preventDefault();
    e.stopPropagation();
  };

  const onPointerDown = (e: PointerEvent) => {
    slid.current = false;
    slide.current = e.pointerType === "touch" ? { x: e.clientX, moved: false } : null;
  };
  const onPointerMove = (e: PointerEvent<HTMLElement>) => {
    if (e.pointerType !== "touch") return setOver(indexOf(e.target as Element, e.currentTarget));
    const s = slide.current;
    if (!s) return;
    if (Math.abs(e.clientX - s.x) > 6) s.moved = true;
    // A finger keeps sending to where it was put down, so look under it.
    const under = s.moved ? indexOf(document.elementFromPoint(e.clientX, e.clientY), e.currentTarget) : null;
    if (under !== null) setOver(under);
  };
  const end = () => {
    slide.current = null;
    setOver(null);
  };
  const onPointerUp = () => {
    if (!slide.current?.moved) return;
    slid.current = true;
    if (over !== null) choose(over);
    end();
  };
  const onClick = (e: MouseEvent<HTMLElement>) => {
    // Some browsers send a click after a short slide, which would undo it.
    if (slid.current) {
      slid.current = false;
      return;
    }
    const i = indexOf(e.target as Element, e.currentTarget);
    if (i === null) return;
    choose(i === at ? null : i);
    // The pointer still rests on it, and would keep reading what was just let go.
    if (i === at) setOver(null);
  };

  return {
    at,
    /** What to read out: the moment pointed at, or the chosen one. */
    read: over ?? at,
    pointing: over !== null && over !== at,
    choose,
    plot,
    handlers: { onKeyDown, onPointerDown, onPointerMove, onPointerUp, onPointerCancel: end, onPointerLeave: end, onClick },
  };
}

export type ChartMoments = ReturnType<typeof useChartMoments>;
