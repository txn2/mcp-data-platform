import { useState } from "react";
import { Pencil } from "lucide-react";

import type { Board, Epic } from "@/api/portal/hooks/work";
import { Person } from "@/components/patterns/Person";
import { IconButton } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { inBase } from "@/lib/inApp";
import { plural } from "@/lib/values";
import { BudgetFacts } from "../../logs/BudgetFacts";
import { PersonName } from "../../parts";
import { toProject, type Navigate } from "../../words";
import { DaySheet, laterThan, PersonSheet } from "../DeskSheets";
import { useSayName } from "../usePeople";
import { EpicProgress } from "../WorkList";
import { isShut, saidDates, sayDay, short, today } from "../workWords";
import { AttributeFacts } from "./AttributeFacts";
import { TalkFacts } from "./TalkFacts";
import { Fact } from "./ThingHead";
import { useEpicChange } from "./useEpicChange";

export type FactOf = "who" | "due";

export const isLate = (e: Epic) => !isShut(e) && Boolean(e.due) && e.due! < today();

/** Changes who looks after an epic, or its day. */
export function FactSheet({ what, epic: e, board, onClose }: { what: FactOf; epic: Epic; board: Board; onClose: () => void }) {
  const change = useEpicChange(e);
  const sayName = useSayName();
  const [failure, setFailure] = useState("");
  const done = (sent: Promise<void>) => void sent.then(onClose, (error: Error) => setFailure(error.message));
  const props = { about: `“${short(e.title)}”`, busy: change.busy, failure, onClose };
  if (what === "due") {
    return <DaySheet {...props} title="Set dates" value={e} ongoing={e.perpetual} note={laterThan(board.items.filter((x) => x.epic === e.id))} onSave={({ start, due }) => done(change.save({ start, ...(!e.perpetual && { due }) }, { start: e.start ?? "", ...(!e.perpetual && { due: e.due ?? "" }) }, saidDates({ start, due })))} />;
  }
  const said = (owner: string) => {
    if (!owner) return "Owner removed";
    const name = sayName(owner, e.project);
    return name === "You" ? "You are now the owner" : `${name} is now the owner`;
  };
  return <PersonSheet {...props} title="Set owner" project={e.project} value={e.owner} onSave={(owner) => done(change.save({ owner }, { owner: e.owner ?? "" }, said(owner)))} />;
}

const Unset = ({ children }: { children: string }) => <span className="text-muted-foreground">{children}</span>;

/** What is known about an epic, beside it. */
export function Facts({ epic: e, can, onOpen, onNavigate }: { epic: Epic; can: boolean; onOpen: (what: FactOf) => void; onNavigate: Navigate }) {
  const change = (label: string, what: FactOf) => can && <IconButton label={label} size="icon-sm" onClick={() => onOpen(what)}><Pencil aria-hidden /></IconButton>;
  return (
    <>
      <Fact label="Progress"><EpicProgress epic={e} wide /></Fact>
      <Fact label="Owner" change={change("Change owner", "who")}>{e.owner ? <Person email={e.owner} /> : <Unset>No owner</Unset>}</Fact>
      <Fact label="Start" change={change("Change start date", "due")}>{e.start ? sayDay(e.start) : <Unset>No start date</Unset>}</Fact>
      {!e.perpetual && <Fact label="Due" change={change("Change due date", "due")} sub={!isShut(e) && <Later epic={e} />}><DueDay epic={e} /></Fact>}
      <Fact label="Type" sub={e.perpetual ? "For work items that do not belong to another epic." : "Close the epic when the work is finished."}>{e.perpetual ? "Ongoing" : "Fixed"}</Fact>
      <AttributeFacts kind="epic" thing={e} can={can} />
      <BudgetFacts kind="epic" id={e.id} />
      {e.sub_project && <BecameProject {...e.sub_project} onNavigate={onNavigate} />}
      <Fact label="Created"><PersonName email={e.created_by} />, {sayDay(e.created_at)}</Fact>
      <TalkFacts id={e.id} onNavigate={onNavigate} />
    </>
  );
}

function DueDay({ epic: e }: { epic: Epic }) {
  if (!e.due) return <Unset>No due date</Unset>;
  return isLate(e) ? <span className="font-medium text-destructive">Was due {sayDay(e.due)}</span> : sayDay(e.due);
}

function Later({ epic: { due, at_risk } }: { epic: Epic }) {
  const n = due ? at_risk.filter((x) => x.due && x.due > due).length : 0;
  return n > 0 && <span className="text-warn">{plural(n, "open item")} {n === 1 ? "is" : "are"} due later than the epic</span>;
}

const BecameProject = ({ id, name, onNavigate }: { id: string; name: string; onNavigate: Navigate }) => (
  <Fact label="Sub-project" sub="Created from this epic">
    <a href={inBase(toProject(id))} onClick={openHere(() => onNavigate(toProject(id)))} className="inline-flex items-center rounded-sm font-medium text-link outline-none hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:min-h-11">{name}</a>
  </Fact>
);
