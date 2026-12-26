import { useState } from "react";
import { Pencil } from "lucide-react";

import type { Board, Epic } from "@/api/portal/hooks/work";
import { Person } from "@/components/patterns/Person";
import { IconButton } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { inBase } from "@/lib/inApp";
import { plural } from "@/lib/values";
import { PersonName } from "../../parts";
import { toProject, type Navigate } from "../../words";
import { DaySheet, laterThan, PersonSheet } from "../DeskSheets";
import { useSayName } from "../usePeople";
import { EpicProgress } from "../WorkList";
import { isShut, nearDay, sayDay, short, today } from "../workWords";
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
    return <DaySheet {...props} title="When should it be done?" value={e.due} note={laterThan(board.items.filter((x) => x.epic === e.id))} onSave={(due) => done(change.save({ due }, { due: e.due ?? "" }, due ? `Due ${nearDay(due)}` : "It has no day now"))} />;
  }
  const said = (owner: string) => {
    if (!owner) return "Nobody looks after it now";
    const name = sayName(owner, e.project);
    return name === "You" ? "You look after it now" : `${name} looks after it now`;
  };
  return <PersonSheet {...props} title="Who looks after it?" project={e.project} value={e.owner} onSave={(owner) => done(change.save({ owner }, { owner: e.owner ?? "" }, said(owner)))} />;
}

const Unset = ({ children }: { children: string }) => <span className="text-muted-foreground">{children}</span>;

/** What is known about an epic, beside it. */
export function Facts({ epic: e, can, onOpen, onNavigate }: { epic: Epic; can: boolean; onOpen: (what: FactOf) => void; onNavigate: Navigate }) {
  const change = (label: string, what: FactOf) => can && <IconButton label={label} size="icon-sm" onClick={() => onOpen(what)}><Pencil aria-hidden /></IconButton>;
  return (
    <>
      <Fact label="Progress"><EpicProgress epic={e} wide /></Fact>
      <Fact label="Who looks after it" change={change("Change who looks after it", "who")}>{e.owner ? <Person email={e.owner} /> : <Unset>Nobody yet</Unset>}</Fact>
      {!e.perpetual && <Fact label="Due" change={change("Change the day", "due")} sub={!isShut(e) && <Later epic={e} />}><DueDay epic={e} /></Fact>}
      <Fact label="Kind" sub={e.perpetual ? "Work that belongs to no other epic goes here. It has no last day." : "Close it when it is done."}>{e.perpetual ? "Ongoing" : "Has an end date"}</Fact>
      {e.sub_project && <BecameProject {...e.sub_project} onNavigate={onNavigate} />}
      <Fact label="Made"><PersonName email={e.created_by} />, {sayDay(e.created_at)}</Fact>
    </>
  );
}

function DueDay({ epic: e }: { epic: Epic }) {
  if (!e.due) return <Unset>No day yet</Unset>;
  return isLate(e) ? <span className="font-medium text-destructive">Was due {sayDay(e.due)}</span> : sayDay(e.due);
}

function Later({ epic: { due, at_risk } }: { epic: Epic }) {
  const n = due ? at_risk.filter((x) => x.due && x.due > due).length : 0;
  return n > 0 && <span className="text-warn">{plural(n, "open item")} in it {n === 1 ? "is" : "are"} due later than that</span>;
}

const BecameProject = ({ id, name, onNavigate }: { id: string; name: string; onNavigate: Navigate }) => (
  <Fact label="It became a project" sub="A sub-project was started from this epic">
    <a href={inBase(toProject(id))} onClick={openHere(() => onNavigate(toProject(id)))} className="inline-flex items-center rounded-sm font-medium text-link outline-none hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:min-h-11">{name}</a>
  </Fact>
);
