import { useEffect, type RefObject } from "react";

const STOPS = 'a[href], button:not(:disabled), input:not(:disabled), select:not(:disabled), textarea:not(:disabled), summary, [contenteditable="true"], [tabindex]:not([tabindex="-1"])';

/**
 * Lets the keyboard scroll a box. Where a box scrolls and nothing in it takes
 * the cursor, the arrow keys would have nowhere to work from, so the box takes
 * it itself. Everywhere else it stays out of the way of the Tab key. The label
 * says what it is, for a box that is not a landmark already.
 */
export function useScrollStop(box: RefObject<HTMLElement | null>, label?: string, across = false): void {
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const check = () => {
      // Whether something in it takes the cursor is the cheaper question.
      const needed = !el.querySelector(STOPS) && (el.scrollHeight > el.clientHeight || (across && el.scrollWidth > el.clientWidth));
      if (needed === (el.tabIndex === 0)) return;
      if (needed) el.tabIndex = 0;
      else el.removeAttribute("tabindex");
      if (!label) return;
      if (needed) {
        el.setAttribute("role", "group");
        el.setAttribute("aria-label", label);
      } else {
        ["role", "aria-label"].forEach((name) => el.removeAttribute(name));
      }
    };
    const sized = new ResizeObserver(check);
    const watch = () => {
      sized.disconnect();
      [el, ...el.children].forEach((part) => sized.observe(part));
      check();
    };
    const changed = new MutationObserver((all) => (all.some((m) => m.target === el) ? watch() : check()));
    changed.observe(el, { childList: true, subtree: true });
    watch();
    return () => {
      sized.disconnect();
      changed.disconnect();
    };
  }, [box, label, across]);
}
