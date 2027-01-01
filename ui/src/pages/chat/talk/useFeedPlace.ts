import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";

/** This close to the end is the end. */
const NEAR = 90;

const topIn = (box: HTMLElement, el: Element) => el.getBoundingClientRect().top - box.getBoundingClientRect().top;
const isAtEnd = (box: HTMLElement) => box.scrollHeight - box.scrollTop - box.clientHeight < NEAR;
const all = (box: HTMLElement) => [...box.querySelectorAll<HTMLElement>("[data-message]")];

/** Something is open over it, so nobody sees it. */
const isCovered = (box: HTMLElement) => box.checkVisibility?.() === false;

interface Kept {
  end: boolean;
  /** What is at the top of the screen, and how far it is from there. */
  el?: HTMLElement;
  top: number;
  /** How far it was scrolled. */
  y: number;
}

/**
 * Where a chat is scrolled to. At its end it stays there as it grows. Anywhere
 * else what the reader looks at stays where it is, whatever comes before or
 * after it. `seen` is the lowest message that was on the screen, by its place
 * in `keys`.
 */
export function useFeedPlace(shown: unknown) {
  const box = useRef<HTMLDivElement>(null);
  const inner = useRef<HTMLDivElement>(null);
  const kept = useRef<Kept>({ end: true, top: 0, y: 0 });
  // Not before it was placed, or what is new would count as read.
  const [atEnd, setAtEnd] = useState(false);
  const placed = useRef(false);
  const [seen, setSeen] = useState<string>();

  const look = useCallback(() => {
    const el = box.current;
    if (!el) return;
    if (isCovered(el)) return setAtEnd(false);
    const rows = all(el);
    const first = rows.find((r) => topIn(el, r) + r.offsetHeight > 0);
    kept.current = { end: isAtEnd(el), el: first, top: first ? topIn(el, first) : 0, y: el.scrollTop };
    setAtEnd(kept.current.end);
    const lowest = rows.filter((r) => topIn(el, r) < el.clientHeight).pop();
    setSeen(lowest?.dataset["message"]);
  }, []);

  const settle = useCallback(() => {
    const el = box.current;
    if (!el) return;
    const { end, el: at, top } = kept.current;
    if (end) el.scrollTop = el.scrollHeight;
    else if (at?.isConnected) el.scrollTop += topIn(el, at) - top;
    kept.current.y = el.scrollTop;
  }, []);

  // What it is told of its own scrolling comes a moment later. Where it grew in
  // that moment the end is further down, and the reader did not leave it.
  const onScroll = useCallback(() => {
    const el = box.current;
    if (el && kept.current.end && el.scrollTop >= kept.current.y && !isAtEnd(el)) settle();
    look();
  }, [settle, look]);

  useLayoutEffect(settle, [settle, shown]);
  // A picture that loads, a box that grows with its text, a window that is made smaller.
  useEffect(() => {
    if (!box.current || !inner.current || typeof ResizeObserver === "undefined") return;
    const sizes = new ResizeObserver(() => {
      settle();
      if (placed.current) look();
    });
    sizes.observe(box.current);
    sizes.observe(inner.current);
    return () => sizes.disconnect();
  }, [settle, look]);

  const toEnd = useCallback(() => {
    kept.current = { end: true, top: 0, y: 0 };
    placed.current = true;
    settle();
    look();
  }, [settle, look]);

  const to = useCallback((el: HTMLElement, block: ScrollLogicalPosition) => {
    el.scrollIntoView?.({ block });
    look();
  }, [look]);

  return { box, inner, atEnd, seen, onScroll, toEnd, to };
}
