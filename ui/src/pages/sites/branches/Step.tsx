import type { ReactNode } from "react";
import { Check } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { plural, sayCount } from "@/lib/values";
import { cn } from "@/lib/utils";

/** One step of releasing a branch, with a tick once nothing is left in it. */
export function Step({ number, title, id, finished = false, action, children }: { number: number; title: string; id: string; finished?: boolean; action?: ReactNode; children: ReactNode }) {
  return (
    <Card role="region" aria-labelledby={id} className="grid grid-cols-[minmax(0,1fr)] gap-3 p-4">
      <div className="flex flex-wrap items-center gap-2">
        <span aria-hidden className={cn("grid size-6 shrink-0 place-items-center rounded-full bg-muted text-xs font-semibold", finished && "text-ok")}>{finished ? <Check className="size-3.5" /> : number}</span>
        <h2 id={id} tabIndex={-1} className="min-w-0 text-base font-semibold wrap-anywhere outline-none">{title}{finished && <span className="sr-only">, finished</span>}</h2>
        {action}
      </div>
      {children}
    </Card>
  );
}

/** Where the reader goes on after a row they worked on is gone. */
export const goToStep = (id: string) => document.getElementById(id)?.focus();

const FIRST = 10;
const MORE = 50;
export const FIRST_ROWS = FIRST;

export function ShowMore({ total, shown, onShown }: { total: number; shown: number; onShown: (n: number) => void }) {
  if (total <= shown) return null;
  const next = Math.min(MORE, total - shown);
  const after = total - shown - next;
  return <div><Button type="button" variant="link" className="-ml-1 px-1" onClick={() => onShown(shown + MORE)}>Show {next} more{after > 0 && `. ${sayCount(after)} are left`}</Button></div>;
}

/** The rows that are done, shown again when asked for. */
export function ShowFinished({ n, word, shown, onShown }: { n: number; word: string; shown: boolean; onShown: (shown: boolean) => void }) {
  if (n === 0) return null;
  const words = shown ? `Show only open ${word}s` : `Show the ${n === 1 ? `finished ${word}` : plural(n, `finished ${word}`)} too`;
  return <div><Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={shown} onClick={() => onShown(!shown)}>{words}</Button></div>;
}

/** What a button of a row is about, for who does not see the row. */
export const Of = ({ path }: { path: string }) => <span className="sr-only"> {path}</span>;
