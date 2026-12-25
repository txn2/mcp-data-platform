import { useMemo, useState } from "react";
import { Plus, TriangleAlert } from "lucide-react";

import type { Board, Epic, WorkItem, WorkRef } from "@/api/portal/hooks/work";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { openHere } from "@/components/ui/list-name";
import { inBase } from "@/lib/inApp";
import { plural, sayCount } from "@/lib/values";
import { toWork, type Navigate } from "../../words";
import { ItemRow } from "../ItemRow";
import type { Desk } from "../useDesk";
import { byDay, dueAfterEnd, fits, isShut, NO_FILTER, sayDue, sayRisk, today } from "../workWords";
import { ShowMore } from "../WorkList";
import { PersonName } from "../../parts";

const FIRST = 20;
const MORE = 50;
const FIND_FROM = 9;
const FEW = 3;

const refOf = ({ id, reference, title, due, state, assignee }: WorkItem): WorkRef => ({ id, reference, title, due, state, assignee });

/** The late items first, then those due after the epic, each once. */
function atRisk(e: Epic, items: WorkItem[]): WorkRef[] {
  const late = items.filter((x) => x.epic === e.id && x.late && x.state !== "closed").sort(byDay).map(refOf);
  return [...late, ...e.at_risk.filter((x) => !late.some((l) => l.id === x.id))];
}

/** What stands in the way of the day it should be done by. */
export function AtRisk({ epic: e, items: work, onNavigate }: { epic: Epic; items: WorkItem[]; onNavigate: Navigate }) {
  const [all, setAll] = useState(false);
  if (isShut(e) || (e.counts.late === 0 && dueAfterEnd(e) === 0)) return null;
  const items = atRisk(e, work);
  return (
    <Card role="region" aria-label="At risk" className="gap-1 px-3.5 py-3">
      <h3 className="flex items-center gap-1.5 font-semibold text-destructive"><TriangleAlert aria-hidden className="size-4" />{sayRisk(e).replace(". ", ", ")}</h3>
      <ul className="grid grid-cols-[minmax(0,1fr)]">
        {(all ? items : items.slice(0, FEW)).map((x) => {
          const to = toWork(e.project, x.reference);
          return (
            <li key={x.id} className="flex flex-wrap items-center gap-x-3">
              <a href={inBase(to)} onClick={openHere(() => onNavigate(to))} className="inline-flex max-w-full items-center rounded-sm font-medium text-link outline-none wrap-anywhere hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring min-h-6 max-md:min-h-11">{x.reference} {x.title}</a>
              <span className="text-xs text-muted-foreground">{sayRefDue(x)}{x.assignee && <>, <PersonName email={x.assignee} /></>}</span>
            </li>
          );
        })}
      </ul>
      {!all && items.length > FEW && <Button type="button" variant="link" className="-ml-1 self-start justify-self-start px-1" onClick={() => setAll(true)}>Show all {items.length}</Button>}
    </Card>
  );
}

const sayRefDue = (x: WorkRef) => {
  const late = Boolean(x.due) && x.due! < today();
  return x.due ? `${late ? "" : "due "}${sayDue({ due: x.due, late })}` : "";
};

/** The work of one epic: what is open first, and of that what is due first. */
export function EpicWork({ epic: e, board, whole, onWhole, can, desk, onNew, onNavigate }: {
  epic: Epic;
  board: Board;
  /** Also what was closed more than 14 days ago. */
  whole: boolean;
  onWhole: (whole: boolean) => void;
  can: boolean;
  desk: Desk;
  onNew: () => void;
  onNavigate: Navigate;
}) {
  const [find, setFind] = useState("");
  const [n, setN] = useState(FIRST);
  const mine = useMemo(() => board.items.filter((x) => x.epic === e.id).sort(byDay), [board.items, e.id]);
  const shown = find.trim() ? mine.filter(fits({ ...NO_FILTER, q: find }, "")) : mine;
  const older = e.counts.closed - mine.filter((x) => x.state === "closed").length;
  return (
    <Card role="region" aria-label="Work" className="gap-1.5 px-3.5 py-3">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="font-semibold">Work <span className="font-normal text-muted-foreground">{sayCount(e.counts.open)} open</span></h3>
        {can && !isShut(e) && <Button type="button" variant="outline" onClick={onNew}><Plus aria-hidden />New work item</Button>}
        {mine.length >= FIND_FROM && <div className="ml-auto w-full md:max-w-64"><SearchInput value={find} onChange={(ev) => setFind(ev.target.value)} aria-label="Find in this epic" placeholder="Find in this epic" /></div>}
      </div>
      {shown.length > 0 && <ul className="grid grid-cols-[minmax(0,1fr)] border-t">{shown.slice(0, n).map((x: WorkItem) => <ItemRow key={x.id} item={x} can={can} desk={desk} find={find} tight onNavigate={onNavigate} />)}</ul>}
      {shown.length === 0 && <p className="text-muted-foreground">{none(e, find, older)}</p>}
      <ShowMore left={shown.length - n} onMore={() => setN(n + MORE)} />
      {!whole && older > 0 && <Button type="button" variant="link" className="-ml-1 self-start justify-self-start px-1" onClick={() => onWhole(true)}>Show {sayCount(older)} closed more than 14 days ago</Button>}
      {whole && <Button type="button" variant="link" className="-ml-1 self-start justify-self-start px-1" onClick={() => onWhole(false)}>Hide what was closed earlier</Button>}
    </Card>
  );
}

function none(e: Epic, find: string, older: number): string {
  if (find.trim()) return "No work in this epic fits.";
  if (older > 0) return `Nothing is open. ${plural(older, "item")} ${older === 1 ? "was" : "were"} closed more than 14 days ago.`;
  return isShut(e) ? "There was no work in it." : "No work in it yet.";
}
