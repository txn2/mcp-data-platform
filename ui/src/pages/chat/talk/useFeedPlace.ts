import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";

/** This close to the end is the end: the last line that was written is on the screen. */
const NEAR = 24;
/** Who wrote a message and its first line. With less of it on the screen it was not seen. */
const START = 48;

const topIn = (box: HTMLElement, el: Element) => el.getBoundingClientRect().top - box.getBoundingClientRect().top;
const isAtEnd = (box: HTMLElement) => box.scrollHeight - box.scrollTop - box.clientHeight < NEAR;
const all = (box: HTMLElement) => [...box.querySelectorAll<HTMLElement>("[data-message]")];

/** Something is open over it, so nobody sees it. */
const isCovered = (box: HTMLElement) => box.checkVisibility?.() === false;

/** Where what the reader has not read begins. */
const lineIn = (box: HTMLElement) => box.querySelector<HTMLElement>("[data-new]");

/** The reader scrolled it from y. A browser does too, to its end, where what is in it gets shorter. */
const wasMoved = (box: HTMLElement, y: number) => box.scrollTop > y || (box.scrollTop < y && box.scrollHeight - box.scrollTop - box.clientHeight > 1);

interface Kept {
  end: boolean;
  /** It just opened with this many messages, and nobody scrolled: it is where its first new message is, or at its end. */
  opened?: number;
  /** What is at the top of the screen, and how far it is from there. */
  el?: HTMLElement;
  top: number;
  /** How far it was scrolled. */
  y: number;
}

/**
 * Where a chat is scrolled to. At its end it stays there as it grows. Anywhere
 * else what the reader looks at stays where it is, whatever comes before or
 * after it. A chat that opens is at its first new message, or at its end where
 * all that is new is on the screen, also once its pictures and names take their
 * space. `seen` is the lowest message that was on the screen, by its place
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
    const { opened, y } = kept.current;
    kept.current = { end: isAtEnd(el), opened: wasMoved(el, y) ? undefined : opened, el: first, top: first ? topIn(el, first) : 0, y: el.scrollTop };
    setAtEnd(kept.current.end);
    const lowest = rows.filter((r) => topIn(el, r) + Math.min(r.offsetHeight, START) < el.clientHeight).pop();
    setSeen(lowest?.dataset["message"]);
  }, []);

  const settle = useCallback(() => {
    const el = box.current;
    if (!el) return;
    const { end, opened, el: at, top } = kept.current;
    const line = opened === undefined ? null : lineIn(el);
    if (end || line) el.scrollTop = el.scrollHeight;
    else if (at?.isConnected) el.scrollTop += topIn(el, at) - top;
    if (line) el.scrollTop += Math.min(0, topIn(el, line));
    kept.current.y = el.scrollTop;
  }, []);

  // What it is told of its own scrolling comes a moment later. Where it grew in
  // that moment the end is further down, and the reader did not leave it.
  const onScroll = useCallback(() => {
    const el = box.current;
    if (!el) return;
    const { end, opened, y } = kept.current;
    if (opened !== undefined && !wasMoved(el, y)) settle();
    else if (end && el.scrollTop >= y && !isAtEnd(el)) settle();
    look();
  }, [settle, look]);

  useLayoutEffect(() => {
    // Somebody wrote since it opened: from here on it goes along at its end.
    if (box.current && all(box.current).length !== kept.current.opened) kept.current.opened = undefined;
    settle();
  }, [settle, shown]);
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

  const begin = useCallback((opened?: number) => {
    kept.current = { end: true, opened, top: 0, y: 0 };
    placed.current = true;
    settle();
    look();
  }, [settle, look]);
  const toEnd = useCallback(() => begin(), [begin]);
  const open = useCallback(() => begin(box.current ? all(box.current).length : 0), [begin]);

  const to = useCallback((el: HTMLElement, block: ScrollLogicalPosition) => {
    kept.current.opened = undefined;
    el.scrollIntoView?.({ block });
    look();
  }, [look]);

  return { box, inner, atEnd, seen, onScroll, open, toEnd, to };
}
