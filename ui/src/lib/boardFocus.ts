import { useCallback, useEffect, useRef, type RefObject } from "react";

/** A menu holds the cursor until it has faded out, and then gives it to a
 * button that may be gone. */
const MENU_GONE = [30, 200];

/** Not a menu that is open: that is the next one, and moving the cursor would scroll it away. */
const isLost = () => {
  const at = document.activeElement;
  return !at || at === document.body || at.closest('[role="menu"]:not([data-state="open"])') !== null;
};

/**
 * Puts the cursor on something once it is drawn. What a person acted on often
 * goes away or moves (a row is removed, a card changes column), and the cursor
 * would be lost with it. The place is named with data-focus. `also` is a second
 * part of the page to look in, such as the foot of a sheet.
 */
export function useFocusAfter(box: RefObject<HTMLElement | null>, also?: HTMLElement | null): (...names: string[]) => void {
  const wanted = useRef<string[]>([]);
  const later = useRef(new Set<ReturnType<typeof setTimeout>>());
  // A look that is still to come ends with the page, not with the next drawing of it.
  useEffect(() => {
    const looks = later.current;
    return () => looks.forEach(clearTimeout);
  }, []);
  useEffect(() => {
    const names = wanted.current;
    if (!names.length) return;
    wanted.current = [];
    const go = () => {
      const places = [box.current, also].flatMap((part) => [...(part?.querySelectorAll<HTMLElement>("[data-focus]") ?? [])]);
      const found = names.map((name) => places.find((el) => el.dataset["focus"] === name)).find(Boolean);
      found?.focus({ preventScroll: true });
      found?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
    };
    go();
    MENU_GONE.forEach((ms) => later.current.add(setTimeout(() => isLost() && go(), ms)));
  });
  /** The first of these that is there takes the cursor after the next change. */
  return useCallback((...names: string[]) => {
    wanted.current = names;
  }, []);
}
