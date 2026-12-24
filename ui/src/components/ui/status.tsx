import * as React from "react";
import { Info } from "lucide-react";

import { cn } from "@/lib/utils";
import { STATUS_WORDS, toneOf, type Tone } from "@/lib/status";
import { Button } from "./button";
import { Sheet } from "./sheet";

const SHAPES: Record<Tone, string> = {
  ok: "rounded-full bg-ok",
  go: "rounded-full border-2 border-primary border-r-transparent motion-safe:animate-spin",
  wait: "rounded-full border-2 border-muted-foreground",
  warn: "bg-warn [clip-path:polygon(50%_0,100%_100%,0_100%)]",
  bad: "scale-[.86] rotate-45 rounded-[1px] bg-destructive",
  off: "h-0.75 -translate-y-0.75 rounded-[1px] bg-muted-foreground",
};

/** The shape alone, beside words that say the rest. */
export function StatusMark({ tone, className }: { tone: Tone; className?: string }) {
  return <i aria-hidden className={cn("inline-block size-2.25 shrink-0", SHAPES[tone], className)} />;
}

/**
 * How something stands: a shape and a word from the one list in lib/status.
 * The reason goes beside it whenever it is not good news.
 */
export function Status({ word, why, tone, className }: { word: string; why?: React.ReactNode; tone?: Tone; className?: string }) {
  return (
    <span className={cn("inline-flex min-w-0 items-baseline gap-1.75", className)}>
      <StatusMark tone={tone ?? toneOf(word)} />
      <span className="min-w-0 wrap-anywhere">
        {word}
        {why && <span className="text-muted-foreground">: {why}</span>}
      </span>
    </span>
  );
}

/** "What the words mean": the words a page uses, each with its meaning. */
export function StatusWords({ words }: { words: string[] }) {
  const [open, setOpen] = React.useState(false);
  const known = STATUS_WORDS.flatMap((g) => g.words);
  const shown = words.flatMap((word) => known.find((k) => k.word === word) ?? []);
  return (
    <>
      <Button variant="outline" onClick={() => setOpen(true)}><Info />What the words mean</Button>
      <Sheet open={open} onClose={() => setOpen(false)} dirty={false} title="What the words mean" footer={<Button onClick={() => setOpen(false)}>Close</Button>}>
        <dl className="grid">
          {shown.map((s) => (
            <div key={s.word} className="grid gap-x-4 gap-y-0.5 border-b py-2.5 last:border-b-0 md:grid-cols-[11rem_minmax(0,1fr)]">
              <dt><Status word={s.word} /></dt>
              <dd className="text-soft-foreground">{s.meaning}</dd>
            </div>
          ))}
        </dl>
      </Sheet>
    </>
  );
}
