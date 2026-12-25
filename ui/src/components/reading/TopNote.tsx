import { useLayoutEffect, useRef, useState, type ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { cn } from "@/lib/utils";

/**
 * Something to know before reading, with what can be done about it. A long
 * message, and any message on a phone, is cut to two lines until asked for.
 */
export function TopNote({ tone, title, children, actions }: { tone?: "warn" | "plain"; title: ReactNode; children?: ReactNode; actions?: ReactNode }) {
  const [all, setAll] = useState(false);
  const [cut, setCut] = useState(false);
  const text = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = text.current;
    if (el && !all) setCut(el.scrollHeight > el.clientHeight + 2);
  }, [title, children, all]);
  return (
    <Note tone={tone}>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <div ref={text} className={cn("min-w-0 flex-1 basis-60 wrap-anywhere", !all && "line-clamp-2")}><b>{title}</b> {children}</div>
        <div className="flex flex-wrap items-center gap-x-3 empty:hidden">
          {(cut || all) && <Button type="button" variant="link" className="px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show the whole message"}</Button>}
          {actions}
        </div>
      </div>
    </Note>
  );
}
