import type { ReactNode } from "react";

import { SearchInput } from "@/components/patterns/SearchInput";
import { Button } from "@/components/ui/button";
import { sayCount } from "@/lib/values";

/** The heading of a card: its name, how many are in it, and what can be done with it. */
export function CountedTitle({ children, count, act }: { children: ReactNode; count: number; act?: ReactNode }) {
  return (
    <span className="flex min-h-control items-center justify-between gap-2 md:min-h-7">
      <span>{children} {count > 0 && <span className="font-normal text-muted-foreground">{sayCount(count)}</span>}</span>
      {act && <span className="flex gap-3">{act}</span>}
    </span>
  );
}

/** Finds one of many on a card. A short list needs none. */
export function FindAmong({ count, from, value, onChange }: { count: number; /** More than this many are searched. */ from: number; value: string; onChange: (text: string) => void }) {
  if (count <= from) return null;
  const label = `Find among ${sayCount(count)}`;
  return <SearchInput type="search" aria-label={label} placeholder={label} value={value} onChange={(e) => onChange(e.target.value)} />;
}

const STEP = 50;

/** How many are shown, and the next ones. `most` is where only a search goes further. */
export function ShowMore({ shown, total, most = Infinity, onShow }: { shown: number; total: number; most?: number; onShow: (count: number) => void }) {
  if (shown === 0 || shown >= total) return null;
  const more = Math.min(STEP, total - shown, most - shown);
  return (
    <div className="flex flex-wrap items-center gap-3">
      {more > 0 && <Button type="button" variant="outline" onClick={() => onShow(shown + more)}>Show {sayCount(more)} more</Button>}
      <span role="status" className="text-muted-foreground">{sayCount(shown)} of {sayCount(total)}{more <= 0 && ". Search to find the others"}</span>
    </div>
  );
}
