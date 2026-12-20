import { useCallback, useEffect, useRef, useState, type RefObject } from "react";
import { zoomed, type Range } from "./timelineState";

// How long a drag or a zoom rests before the address takes it.
const REST = 250;

/**
 * useLiveRange is the range the drawing shows while it is dragged or zoomed,
 * and settle, which is told once the reader rests (#3159). The address changes
 * once a movement, so Back does not step through every pixel of it.
 */
export function useLiveRange(range: Range, settle: (r: Range) => void): { live: Range; move: (next: (r: Range) => Range) => void } {
  const [moved, setMoved] = useState<Range | null>(null);
  const settling = useRef(settle);
  settling.current = settle;
  const [from, to] = range;
  useEffect(() => setMoved(null), [from, to]);
  useEffect(() => {
    if (!moved) return;
    const t = setTimeout(() => settling.current(moved), REST);
    return () => clearTimeout(t);
  }, [moved]);
  const move = useCallback((next: (r: Range) => Range) => setMoved((m) => next(m ?? [from, to])), [from, to]);
  return { live: moved ?? range, move };
}

interface Grip {
  x: number;
  range: Range;
}

/** Pointer and wheel handling of a drawing width pixels wide that starts left pixels in. */
export function useDragAndZoom(host: RefObject<HTMLDivElement | null>, live: Range, move: (next: (r: Range) => Range) => void, left: number, width: number) {
  const pointers = useRef(new Map<number, number>());
  const grip = useRef<Grip | null>(null);
  const dragged = useRef(false);
  const latest = useRef(live);
  latest.current = live;

  const atPixel = useCallback(
    (clientX: number, [from, to]: Range) => {
      const box = host.current?.getBoundingClientRect();
      return from + ((clientX - (box?.left ?? 0) - left) / width) * (to - from);
    },
    [host, left, width],
  );

  useEffect(() => {
    const el = host.current;
    if (!el) return;
    // React listens for the wheel passively, and a passive listener cannot keep
    // the page from scrolling under the drawing.
    const onWheel = (e: WheelEvent) => {
      e.preventDefault();
      if (Math.abs(e.deltaX) > Math.abs(e.deltaY)) {
        move(([f, t]) => shifted([f, t], (e.deltaX / width) * (t - f)));
        return;
      }
      move((r) => zoomed(r, Math.exp(Math.max(-60, Math.min(60, e.deltaY)) * 0.006), atPixel(e.clientX, r)));
    };
    el.addEventListener("wheel", onWheel, { passive: false });
    return () => el.removeEventListener("wheel", onWheel);
  }, [host, move, atPixel, width]);

  const onPointerUp = (e: React.PointerEvent) => {
    pointers.current.delete(e.pointerId);
    grip.current = pointers.current.size ? { x: middle(pointers.current), range: latest.current } : null;
  };
  const onPointerDown = (e: React.PointerEvent) => {
    pointers.current.set(e.pointerId, e.clientX);
    dragged.current = false;
    grip.current = { x: middle(pointers.current), range: latest.current };
  };
  const onPointerMove = (e: React.PointerEvent) => {
    const g = grip.current;
    if (!g || !pointers.current.has(e.pointerId)) return;
    if (e.buttons === 0) return onPointerUp(e); // let go outside the drawing
    const before = apart(pointers.current);
    pointers.current.set(e.pointerId, e.clientX);
    const now = apart(pointers.current);
    if (before > 0 && now > 0) {
      dragged.current = true;
      const at = middle(pointers.current);
      move((r) => zoomed(r, before / now, atPixel(at, r)));
      return;
    }
    const by = middle(pointers.current) - g.x;
    if (!dragged.current && Math.abs(by) < 4) return;
    dragged.current = true;
    e.currentTarget.setPointerCapture?.(e.pointerId);
    move(() => shifted(g.range, (-by / width) * (g.range[1] - g.range[0])));
  };
  return { onPointerDown, onPointerMove, onPointerUp, onPointerCancel: onPointerUp, dragged };
}

/** shifted is range moved by ms. */
export const shifted = ([f, t]: Range, ms: number): Range => [Math.round(f + ms), Math.round(t + ms)];

const middle = (p: Map<number, number>) => [...p.values()].reduce((a, b) => a + b, 0) / Math.max(1, p.size);

/** apart is the distance between two fingers, 0 for one. */
function apart(p: Map<number, number>): number {
  const [a, b] = [...p.values()];
  return a === undefined || b === undefined ? 0 : Math.max(1, Math.abs(a - b));
}
