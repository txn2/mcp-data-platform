import { useLayoutEffect, useRef, useState, type RefObject } from "react";

/** Whether the last thing in a bar has gone to a second line. */
function wraps(bar: HTMLElement): boolean {
  const shown = Array.from(bar.children).filter((c): c is HTMLElement => c instanceof HTMLElement && c.offsetHeight > 0);
  const [first] = shown;
  const last = shown[shown.length - 1];
  return first !== undefined && last !== undefined && last.offsetTop >= first.offsetTop + first.offsetHeight;
}

/**
 * useFolded says when what a bar holds does not fit on one line, so that it
 * draws less. It is measured before the reader sees it, and again when `now`
 * changes, since a choice can make the bar longer. It stays until the bar is
 * wider or `holds` names other things. Nothing is folded away while it is open.
 */
export function useFolded(ref: RefObject<HTMLElement | null>, on: boolean, width: number, holds: string, now?: unknown): boolean {
  const [short, setShort] = useState({ width: 0, holds });
  const folded = on && short.holds === holds && width <= short.width;
  useLayoutEffect(() => {
    const bar = ref.current;
    if (on && !folded && bar && !bar.querySelector('[aria-expanded="true"]') && wraps(bar)) setShort({ width, holds });
  }, [ref, on, folded, width, holds, now]);
  return folded;
}

/**
 * useFoldedBar is useFolded for a bar with a window of its own, such as every
 * filter. Whether the window is open is kept here and not with its button,
 * which is another one in a folded bar.
 */
export function useFoldedBar(on: boolean, width: number, holds: string, now: unknown) {
  const bar = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false);
  const folded = useFolded(bar, on, width, holds, open || now);
  return { bar, folded, open, setOpen };
}
