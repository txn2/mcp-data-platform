import { useSyncExternalStore } from "react";

const read = () => document.documentElement.classList.contains("dark");

function watch(changed: () => void) {
  const seen = new MutationObserver(changed);
  seen.observe(document.documentElement, { attributes: true, attributeFilter: ["class"] });
  return () => seen.disconnect();
}

/** Whether the page is drawn in its dark colors, now and after they are changed. The shared page has no store to ask. */
export const usePageDark = (): boolean => useSyncExternalStore(watch, read, () => false);
