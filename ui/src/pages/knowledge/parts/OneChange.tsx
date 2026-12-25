import { useMemo, useState, type ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { ChangedWords } from "@/components/ui/compare";
import { When } from "@/components/ui/values";
import { compareWords } from "@/lib/compare";

/** What was there and what is there now, with the difference marked. */
export function Difference({ label, before, after, said = true }: { label?: string; before: string; after: string; /** Says when one of them is empty. */ said?: boolean }) {
  const words = useMemo(() => compareWords(before, after), [before, after]);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-0.5">
      {label && <span className="font-medium">{label}</span>}
      {said && before === "" && <span className="text-muted-foreground">There was nothing before.</span>}
      {said && after === "" && <span className="text-muted-foreground">It is empty now. Before:</span>}
      <div className="max-h-80 overflow-auto whitespace-pre-line wrap-anywhere" tabIndex={0} role="group" aria-label="What is different"><ChangedWords words={words} /></div>
    </div>
  );
}

/** One entry of a history: what, who and when, and the difference once it is opened. */
export function OneChange({ title, by, at, children, onPutBack, putBackLabel = "Put the old one back" }: {
  title: string;
  by: string;
  at: string;
  /** What is different. Without it there is nothing to open. */
  children?: ReactNode;
  /** Left out where the reader may not change it. */
  onPutBack?: () => Promise<void>;
  putBackLabel?: string;
}) {
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const back = async () => {
    setBusy(true);
    await onPutBack?.();
    setBusy(false);
    setOpen(false);
  };
  return (
    <li className="grid grid-cols-[minmax(0,1fr)] gap-0.5 border-b py-1.5 last:border-b-0">
      {children
        ? <Button type="button" variant="link" className="-ml-1 h-auto min-h-control justify-self-start px-1 text-left whitespace-normal md:min-h-6" aria-expanded={open} onClick={() => setOpen(!open)}>{title}</Button>
        : <span className="wrap-anywhere">{title}</span>}
      <span className="text-xs text-muted-foreground"><bdi>{by}</bdi>, <When at={at} /></span>
      {open && (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-2 py-1.5">
          {children}
          {onPutBack && <div><Button type="button" variant="outline" busy={busy && "Putting it back…"} onClick={() => void back()}>{putBackLabel}</Button></div>}
        </div>
      )}
    </li>
  );
}
