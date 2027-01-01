import { useEffect, useRef } from "react";

// What this tab shows, for the stream to tell of (#3601).

const shown = new Map<string, Set<() => void>>();
let changed: ((items: string[]) => void) | undefined;

const items = () => [...shown.keys()];

/** Tells `onItems` what this tab shows, now and whenever it changes. */
export function followItems(onItems: (items: string[]) => void): () => void {
  changed = onItems;
  onItems(items());
  return () => {
    if (changed === onItems) changed = undefined;
  };
}

/** Something was said about an item. */
export const itemChanged = (item: string) => shown.get(item)?.forEach((read) => read());

/** Anything may have been said about any of them. */
export const everyItemChanged = () => shown.forEach((reads) => reads.forEach((read) => read()));

/** Calls `onChange` when something is said about an item, while it is on the page. */
export function useLiveItem(type: string, id: string, onChange: () => void) {
  const read = useRef(onChange);
  read.current = onChange;
  useEffect(() => {
    if (!id) return;
    const item = `${type}:${id}`;
    const mine = () => read.current();
    const reads = shown.get(item) ?? new Set();
    reads.add(mine);
    if (!shown.has(item)) {
      shown.set(item, reads);
      changed?.(items());
    }
    return () => {
      reads.delete(mine);
      if (reads.size > 0) return;
      shown.delete(item);
      changed?.(items());
    };
  }, [type, id]);
}
