import { useState } from "react";
import { TriangleAlert } from "lucide-react";

import { useSourcesInTrouble, type ListedSource } from "@/api/admin/hooks/webhookList";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { plural, sayCount } from "@/lib/values";
import { outcomeTitle, sayMinutes, since, sourceAt } from "../words";
import { refusedOf } from "./address";

const FEW = 3;

const lower = (text: string) => text.charAt(0).toLowerCase() + text.slice(1);

function refusedAll({ refused_24h: n, refused_most: most }: ListedSource): string {
  const why = most ? ` ${n === 1 ? "The reason" : "The most frequent reason"}: ${lower(outcomeTitle(most.outcome))}.` : "";
  return `No event arrived, and ${n === 1 ? "one request was" : `all ${sayCount(n)} requests of the last 24 hours were`} refused.${why}`;
}

/** What is wrong, and what happens next. */
function sayTrouble(s: ListedSource): string {
  const n = s.problem?.count ?? 0;
  switch (s.problem?.kind) {
    case "files_not_made":
      return `${plural(n, "file")} of events ${n === 1 ? "is" : "are"} not made yet. Nothing is lost: the events can be queried, and the portal tries again by itself.`;
    case "cannot_read":
      return s.kind === "imap" ? "The portal cannot read the mailbox. The messages stay there, and it tries again by itself." : "The portal cannot read the database. It tries again by itself.";
    case "all_refused":
      return refusedAll(s);
    default:
      return `No event for ${s.last_event_at ? since(s.last_event_at) : "a long time"}. People are told when it is silent for ${sayMinutes(s.silent_after_minutes)}.`;
  }
}

function ShowError({ name, note, shown, onShow }: { name: string; note?: string; shown: boolean; onShow: (shown: boolean) => void }) {
  if (!note) return null;
  const word = shown ? "Hide the error" : "Show the error";
  return <Button type="button" variant="ghost" aria-expanded={shown} aria-label={`${word} of ${name}`} onClick={() => onShow(!shown)}>{word}</Button>;
}

function Line({ source, go }: { source: ListedSource; go: (path: string) => void }) {
  const [shown, setShown] = useState(false);
  const { name, problem } = source;
  const refuses = problem?.kind === "all_refused";
  return (
    <li className="flex flex-wrap items-start gap-x-3 gap-y-1 border-t py-2 first:border-t-0">
      <div className="grid min-w-0 flex-1 basis-64">
        <b className="wrap-anywhere">{name}</b>
        <span>{sayTrouble(source)}</span>
        {shown && problem?.note && <span className="text-xs wrap-anywhere text-muted-foreground">Since {since(problem.since ?? "")}: {problem.note}</span>}
      </div>
      <div className="flex flex-wrap gap-1">
        {refuses ? <Button type="button" variant="ghost" aria-label={`Show them, the refused requests of ${name}`} onClick={() => go(refusedOf(name))}>Show them</Button> : <ShowError name={name} note={problem?.note} shown={shown} onShow={setShown} />}
        <Button type="button" variant="ghost" aria-label={`Open ${name}`} onClick={() => go(sourceAt(name))}>Open</Button>
      </div>
    </li>
  );
}

/** The sources somebody has to act on, before the list, with the reason and what happens next. */
export function Trouble({ go }: { go: (path: string) => void }) {
  const [all, setAll] = useState(false);
  const { data } = useSourcesInTrouble();
  if (!data || data.total === 0) return null;
  const { items, total } = data;
  return (
    <Card className="grid gap-1 border-warn px-3.5 py-3">
      <h2 className="flex items-center gap-2 text-base font-semibold"><TriangleAlert aria-hidden className="size-4 text-warn" />{total === 1 ? "One source needs attention" : `${sayCount(total)} sources need attention`}</h2>
      <ul>{(all ? items : items.slice(0, FEW)).map((s) => <Line key={s.name} source={s} go={go} />)}</ul>
      {items.length > FEW && <div><Button type="button" variant="link" className="px-0" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayCount(items.length)}`}</Button></div>}
    </Card>
  );
}
