import { useEffect, useRef, type ReactNode } from "react";
import { ArrowLeft, X } from "lucide-react";

import { IconButton } from "@/components/ui/button";
import { useChatPlace } from "../place";

/** What is open beside a chat, or over it where there is no room. */
export function Side({ name, title, about, onClose, children }: { /** For a screen reader. */ name: string; title: string; about?: ReactNode; onClose: () => void; children: ReactNode }) {
  const { phone } = useChatPlace();
  const head = useRef<HTMLHeadingElement>(null);
  // The cursor comes along, and goes back to what opened it: the page does that, since this is gone by then.
  useEffect(() => {
    const own = head.current?.closest("aside");
    if (!own?.contains(document.activeElement)) head.current?.focus({ preventScroll: true });
  }, []);
  return (
    <aside aria-label={name} className="flex min-h-0 min-w-0 flex-col bg-card md:border-l" onKeyDown={(e) => { if (e.key === "Escape" && !e.defaultPrevented) { e.stopPropagation(); onClose(); } }}>
      <div className="flex min-h-14 shrink-0 items-center gap-2 border-b py-2 pr-2 pl-3">
        {phone && <IconButton label="Back to the chat" className="-ml-2" onClick={onClose}><ArrowLeft aria-hidden /></IconButton>}
        <div className="grid min-w-0 flex-1">
          <h3 ref={head} tabIndex={-1} className="text-base font-semibold outline-none">{title}</h3>
          {about && <span className="truncate text-xs text-muted-foreground">{about}</span>}
        </div>
        {!phone && <IconButton label={`Close ${title}`} onClick={onClose}><X aria-hidden /></IconButton>}
      </div>
      {children}
    </aside>
  );
}
