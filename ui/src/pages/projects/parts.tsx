import { useEffect, useId } from "react";

import { SearchInput } from "@/components/patterns/SearchInput";
import { Card } from "@/components/ui/card";
import { openHere } from "@/components/ui/list-name";
import { inBase } from "@/lib/inApp";
import { useAhead, wordsKey } from "@/lib/useAhead";
import { useLatest } from "@/lib/useLatest";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import type { Navigate } from "./words";

// Small pieces the pages of a project are made of.

/** One subject of a page, under its heading. */
export function PartCard({ title, count, said, side, className, children }: { title: string; count?: number; /** Beside the title, in place of a count: "16 entries". */ said?: string; side?: React.ReactNode; className?: string; children: React.ReactNode }) {
  const id = useId();
  return (
    <Card role="region" aria-labelledby={id} className={cn("grid grid-cols-[minmax(0,1fr)] content-start gap-1.5 px-3.5 py-3", className)}>
      <div className="flex min-h-control flex-wrap items-center justify-between gap-x-2">
        <h3 id={id} className="font-semibold">{title}{count !== undefined && <span className="ml-1.5 font-normal text-muted-foreground">{sayCount(count)}</span>}{said && <>{" "}<span className="ml-1 font-normal text-muted-foreground">{said}</span></>}</h3>
        {side && <div className="flex items-center gap-1">{side}</div>}
      </div>
      {children}
    </Card>
  );
}

/** A link inside the portal. A new tab or window stays the browser's to open. */
export function LinkTo({ to, onNavigate, className, children, ...more }: { to: string; onNavigate: Navigate } & Omit<React.ComponentProps<"a">, "href" | "onClick">) {
  return (
    <a href={inBase(to)} onClick={openHere(() => onNavigate(to))} className={cn("flex w-fit max-w-full items-center rounded-sm outline-none hover:text-link hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:min-h-11", className)} {...more}>
      {children}
    </a>
  );
}

export { PersonName } from "@/components/patterns/Person";

export const ArchivedTag = () => <span className="ml-1.5 rounded-sm bg-muted px-1.5 text-xs font-medium whitespace-nowrap">Archived</span>;

/** What is typed is drawn at once, and goes into the address when the typing stops. */
export function FindBox({ label, value, onChange, className = "min-w-40 flex-1 md:max-w-70 max-md:min-w-[70%]" }: { label: string; value: string; onChange: (text: string) => void; className?: string }) {
  const { value: text, set: setText, sent } = useAhead(value, wordsKey);
  const send = useLatest((words: string) => {
    sent(words);
    onChange(words);
  });
  useEffect(() => {
    if (wordsKey(text) === wordsKey(value)) return;
    const timer = setTimeout(() => send.current(text), 200);
    return () => clearTimeout(timer);
  }, [text, value, send]);
  return <SearchInput type="search" aria-label={label} placeholder={label} value={text} onChange={(e) => setText(e.target.value)} className={className} />;
}

export { SheetButtons } from "@/components/ui/sheet-buttons";
