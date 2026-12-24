import * as React from "react";

const GAP = 3;
const EDGE = 10;
const HIGH = 380;
const LOW = 200;
const ENOUGH = 230;

/** Puts a list right under its box, or above it where there is more room, and never past the window. */
function place(list: HTMLElement, box: DOMRect) {
  const below = window.innerHeight - box.bottom - EDGE;
  const above = box.top - EDGE;
  const up = below < ENOUGH && above > below;
  Object.assign(list.style, { left: "0px", top: "0px", width: `${box.width}px`, maxHeight: `${Math.max(LOW, Math.min(HIGH, up ? above : below))}px` });
  // Something around it may be what "fixed" is measured from, so where it
  // landed says how far it is from the corner of the window.
  const from = list.getBoundingClientRect();
  list.style.left = `${box.left - from.left}px`;
  list.style.top = `${(up ? box.top - GAP - from.height : box.bottom + GAP) - from.top}px`;
}

/**
 * Keeps a list beside its box while it is open. It is placed in the window and
 * not in the page, so a scrolling window around the box does not cut it off.
 */
export function useBeside(box: React.RefObject<HTMLElement | null>, list: React.RefObject<HTMLElement | null>, on: boolean) {
  React.useLayoutEffect(() => {
    if (!on) {
      list.current?.removeAttribute("style");
      return;
    }
    const put = () => { if (box.current && list.current) place(list.current, box.current.getBoundingClientRect()); };
    put();
    const moved = (e: Event) => { if (!(e.target instanceof Node && list.current?.contains(e.target))) put(); };
    window.addEventListener("scroll", moved, true);
    window.addEventListener("resize", put);
    const grown = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(put);
    if (box.current) grown?.observe(box.current);
    if (list.current) grown?.observe(list.current);
    return () => {
      window.removeEventListener("scroll", moved, true);
      window.removeEventListener("resize", put);
      grown?.disconnect();
    };
  }, [box, list, on]);
}
