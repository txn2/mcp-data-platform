import { useEffect, useRef, useState } from "react";
import type { TextQuoteAnchor } from "@/api/portal/types";
import { findPassage, showsWholeText } from "./passages";

/** A passage that threads are about, and which they are. */
export interface Mark {
  quote: TextQuoteAnchor;
  ids: string[];
}

const MARKS = "feedback-passages";
const CHOSEN = "feedback-passage-open";
/** How the marks look. They are drawn over the text, and change nothing in it. */
export const MARK_STYLE = `::highlight(${MARKS}){background-color:color-mix(in srgb,var(--color-warn) 22%,transparent);text-decoration:underline 2px var(--color-warn)}::highlight(${CHOSEN}){background-color:color-mix(in srgb,var(--color-warn) 45%,transparent);text-decoration:underline 2px var(--color-warn)}`;

const drawn = () => typeof CSS !== "undefined" && "highlights" in CSS && typeof Highlight !== "undefined";

const holds = (range: Range, e: MouseEvent) => [...range.getClientRects()].some((r) => e.clientX >= r.left && e.clientX <= r.right && e.clientY >= r.top && e.clientY <= r.bottom);

/**
 * Marks the passages open threads are about in the item beside the panel, and
 * opens them when they are pressed. The list in the panel reaches the same
 * threads by keyboard. A browser that cannot draw the marks shows none.
 */
export function useMarks(marks: Mark[], chosen: string | null, onOpen: (ids: string[]) => void) {
  const open = useRef(onOpen);
  useEffect(() => {
    open.current = onOpen;
  });
  const key = JSON.stringify(marks);
  useEffect(() => {
    if (!drawn()) return;
    let ranges: { range: Range; ids: string[] }[] = [];
    const draw = () => {
      ranges = (JSON.parse(key) as Mark[]).flatMap(({ quote, ids }) => {
        const range = findPassage(quote);
        return range ? [{ range, ids }] : [];
      });
      CSS.highlights.set(MARKS, new Highlight(...ranges.filter((r) => !r.ids.includes(chosen ?? "")).map((r) => r.range)));
      CSS.highlights.set(CHOSEN, new Highlight(...ranges.filter((r) => r.ids.includes(chosen ?? "")).map((r) => r.range)));
    };
    draw();
    // The item may still be loading, or show another part of itself.
    let soon = 0;
    const watch = new MutationObserver(() => {
      window.clearTimeout(soon);
      soon = window.setTimeout(draw, 200);
    });
    watch.observe(document.querySelector("main") ?? document.body, { childList: true, subtree: true });
    const press = (e: MouseEvent) => {
      // Choosing words, or following a link, is not opening a thread.
      if (!window.getSelection()?.isCollapsed || (e.target as Element | null)?.closest?.("a, button")) return;
      const hit = ranges.find((r) => holds(r.range, e));
      if (hit) open.current(hit.ids);
    };
    document.addEventListener("click", press);
    return () => {
      window.clearTimeout(soon);
      watch.disconnect();
      document.removeEventListener("click", press);
      CSS.highlights.delete(MARKS);
      CSS.highlights.delete(CHOSEN);
    };
  }, [key, chosen]);
}

/** Whether the item no longer has a passage. Said only where its whole text is on the page. */
export function useGone(quote: TextQuoteAnchor | undefined): boolean {
  const [gone, setGone] = useState(false);
  const exact = quote?.exact;
  useEffect(() => {
    if (!exact) return;
    // After the item has been drawn.
    const look = window.setTimeout(() => setGone(showsWholeText() && findPassage({ type: "text_quote", exact }) === null), 500);
    return () => window.clearTimeout(look);
  }, [exact]);
  return gone;
}
