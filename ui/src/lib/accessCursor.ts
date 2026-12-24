import { useEffect, useRef, type RefObject } from "react";

/**
 * A row's buttons go away while it is saved, and the row itself when it is
 * removed. This gives the cursor back to that row, else to the one beside it,
 * unless the reader has gone somewhere else since.
 */
export function useRowCursor(panel: RefObject<HTMLElement | null>, ids: string[], busy: Record<string, string>) {
  const from = useRef<{ id: string; at: number } | null>(null);
  const row = (id: string | undefined) => (id === undefined ? null : panel.current?.querySelector<HTMLElement>(`[data-access="${CSS.escape(id)}"] button`));
  useEffect(() => {
    const was = from.current;
    if (!was || busy[was.id]) return;
    // What had the cursor is gone: it is on the page, or on the window around the list.
    if (!document.activeElement?.contains(panel.current)) return;
    const at = Math.min(was.at, ids.length - 1);
    (row(was.id) ?? row(ids[at]) ?? panel.current?.querySelector<HTMLElement>("[data-access-start]"))?.focus();
  });
  return (id: string) => {
    from.current = { id, at: Math.max(ids.indexOf(id), 0) };
  };
}
