import { useEffect, useRef, type KeyboardEvent, type MouseEvent, type PointerEvent, type RefObject } from "react";

import { useLatest } from "@/lib/useLatest";
import { moved, zoomAt } from "./camera";
import type { Camera } from "./paint";

// How the reader moves the drawing: with a mouse, a trackpad, fingers and keys.

interface Moves {
  move: (to: (was: Camera) => Camera) => void;
  zoom: (by: number) => void;
  press: (x: number, y: number) => void;
  open: (x: number, y: number) => void;
  /** Where the pointer is, or null when it has left. */
  point: (at: [number, number] | null) => void;
  clear: () => void;
}

type Spot = [x: number, y: number];

/** Less than this is a press, not a move. */
const SHAKE = 4;
const STEP = 70;
const KEYS: Record<string, Spot> = { ArrowLeft: [STEP, 0], ArrowRight: [-STEP, 0], ArrowUp: [0, STEP], ArrowDown: [0, -STEP] };
const CLOSER: Record<string, number> = { "+": 1.5, "=": 1.5, "-": 1 / 1.5 };
/** How far one line and one page of a wheel are, in pixels. */
const UNITS = [1, 16, 400];

const spotOf = (e: MouseEvent | globalThis.WheelEvent, canvas: HTMLElement): Spot => {
  const { left, top } = canvas.getBoundingClientRect();
  return [e.clientX - left, e.clientY - top];
};
const between = ([a, b]: Spot[]): number => Math.hypot(a![0] - b![0], a![1] - b![1]);
const middle = (spots: Spot[]): Spot => [spots.reduce((sum, s) => sum + s[0], 0) / spots.length, spots.reduce((sum, s) => sum + s[1], 0) / spots.length];

export function useMoves(canvas: RefObject<HTMLCanvasElement | null>, given: Moves) {
  const live = useLatest(given);
  const down = useRef(new Map<number, Spot>());
  const start = useRef<{ at: Spot; dragged: boolean }>({ at: [0, 0], dragged: false });

  useEffect(() => {
    // React listens to the wheel without a way to keep the page from scrolling.
    const el = canvas.current!;
    const wheel = (e: globalThis.WheelEvent) => {
      e.preventDefault();
      const by = 2 ** (-e.deltaY * UNITS[e.deltaMode]! * (e.ctrlKey ? 0.01 : 0.002));
      live.current.move((was) => zoomAt(was, by, spotOf(e, el)));
    };
    el.addEventListener("wheel", wheel, { passive: false });
    return () => el.removeEventListener("wheel", wheel);
  }, [canvas, live]);

  const drag = (e: PointerEvent<HTMLCanvasElement>) => {
    const now = spotOf(e, e.currentTarget);
    if (!start.current.dragged && Math.hypot(now[0] - start.current.at[0], now[1] - start.current.at[1]) < SHAKE) return;
    start.current.dragged = true;
    const before = [...down.current.values()];
    down.current.set(e.pointerId, now);
    const after = [...down.current.values()];
    const [from, to] = [middle(before), middle(after)];
    const by = after.length > 1 ? between(after) / Math.max(1, between(before)) : 1;
    live.current.move((was) => zoomAt(moved(was, to[0] - from[0], to[1] - from[1]), by, to));
  };
  const up = (e: PointerEvent<HTMLCanvasElement>) => {
    const last = down.current.size === 1;
    down.current.delete(e.pointerId);
    if (last && !start.current.dragged && e.type === "pointerup") live.current.press(...start.current.at);
  };

  return {
    onPointerDown: (e: PointerEvent<HTMLCanvasElement>) => {
      if (e.button !== 0) return;
      const at = spotOf(e, e.currentTarget);
      if (down.current.size === 0) start.current = { at, dragged: false };
      down.current.set(e.pointerId, at);
      e.currentTarget.setPointerCapture(e.pointerId);
    },
    onPointerMove: (e: PointerEvent<HTMLCanvasElement>) => {
      if (down.current.has(e.pointerId)) drag(e);
      else if (e.pointerType !== "touch") live.current.point(spotOf(e, e.currentTarget));
    },
    onPointerUp: up,
    onPointerCancel: up,
    onPointerLeave: () => live.current.point(null),
    onDoubleClick: (e: MouseEvent<HTMLCanvasElement>) => live.current.open(...spotOf(e, e.currentTarget)),
    onKeyDown: (e: KeyboardEvent) => {
      const by = KEYS[e.key];
      if (by) live.current.move((was) => moved(was, ...by));
      else if (CLOSER[e.key]) live.current.zoom(CLOSER[e.key]!);
      else if (e.key === "Escape") live.current.clear();
      else return;
      e.preventDefault();
    },
  };
}
