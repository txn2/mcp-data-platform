import * as React from "react";

type Box = React.RefObject<HTMLElement | null>;

const linkOf = (box: Box, id: string) => box.current?.querySelector<HTMLElement>(`[data-row="${CSS.escape(id)}"] a`);

/**
 * Closing the row beside a list gives the cursor back to it, also when the
 * reader has moved on to another one. While its page still loads the cursor
 * waits on the title, and goes to the row unless the reader has moved it.
 */
export function useBackToRow(box: Box, heading: Box, open: string | null | undefined, rows: unknown) {
  const last = React.useRef<string | null>(null);
  const awaited = React.useRef<string | null>(null);
  React.useEffect(() => {
    const closed = open ? null : last.current;
    last.current = open ?? null;
    if (!closed) return;
    const link = linkOf(box, closed);
    awaited.current = link ? null : closed;
    (link ?? heading.current)?.focus();
  }, [open, box, heading]);
  React.useEffect(() => {
    const id = awaited.current;
    if (!id) return;
    const link = document.activeElement === heading.current ? linkOf(box, id) : null;
    if (link || document.activeElement !== heading.current || open) awaited.current = null;
    link?.focus();
  }, [open, rows, box, heading]);
}
