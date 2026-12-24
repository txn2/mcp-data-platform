import { useEffect, useState } from "react";

/** Whether what is in a box is wider than the box, so that it scrolls. */
export function useOverflows(box: React.RefObject<HTMLElement | null>, watch = true): boolean {
  const [over, setOver] = useState(false);
  useEffect(() => {
    const el = box.current;
    if (!el || !watch || typeof ResizeObserver === "undefined") return;
    const read = () => setOver(el.scrollWidth > el.clientWidth + 1);
    const seen = new ResizeObserver(read);
    seen.observe(el);
    if (el.firstElementChild) seen.observe(el.firstElementChild);
    read();
    return () => seen.disconnect();
  }, [box, watch]);
  return over;
}
