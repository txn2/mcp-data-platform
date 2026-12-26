import { useState, type ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { Loading, NotLoaded } from "@/components/ui/say";
import { Part } from "./ThingPage";

const FIRST = 3;
const STEP = 20;

interface HistoryPartProps<C> {
  title?: string;
  changes: C[] | undefined;
  failed: boolean;
  onAgain: () => void;
  none: string;
  children: (change: C) => ReactNode;
}

/** Every change of one thing, the newest first. A history that did not load leaves the rest of the page as it is. */
export function HistoryPart<C>({ title = "History", changes, failed, onAgain, none, children }: HistoryPartProps<C>) {
  if (failed) return <Part title={title}><NotLoaded small what="The history" onRetry={onAgain} /></Part>;
  if (!changes) return <Part title={title}><Loading label="Loading the history" /></Part>;
  return <Part title={title}>{changes.length ? <Entries title={title} changes={changes}>{children}</Entries> : <p className="text-muted-foreground">{none}</p>}</Part>;
}

function Entries<C>({ title, changes, children }: { title: string; changes: C[]; children: (change: C) => ReactNode }) {
  const [limit, setLimit] = useState(FIRST);
  const rest = changes.length - limit;
  return (
    <>
      <ul aria-label={title}>{changes.slice(0, limit).map(children)}</ul>
      {rest > 0 && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={() => setLimit(limit + STEP)}>Show {Math.min(STEP, rest)} more of {changes.length}</Button>}
    </>
  );
}
