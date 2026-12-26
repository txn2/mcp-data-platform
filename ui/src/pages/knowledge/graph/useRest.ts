import { useLayoutEffect, useState, type RefObject } from "react";

/** Below this the page scrolls instead. */
const LEAST = 420;

/** How much of the page's height is left from an element down, as the window and what is above it change. */
export function useRest(box: RefObject<HTMLElement | null>): number {
  const [height, setHeight] = useState(LEAST);
  useLayoutEffect(() => {
    const el = box.current!;
    const page = el.closest("main") ?? document.documentElement;
    const measure = () => {
      const above = el.getBoundingClientRect().top - page.getBoundingClientRect().top + page.scrollTop;
      setHeight(Math.max(LEAST, Math.floor(page.clientHeight - above)));
    };
    const watch = new ResizeObserver(measure);
    watch.observe(page);
    for (const before of el.parentElement!.children) if (before !== el) watch.observe(before);
    measure();
    return () => watch.disconnect();
  }, [box]);
  return height;
}
