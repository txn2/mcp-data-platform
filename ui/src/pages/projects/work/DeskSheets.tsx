import { useState } from "react";
import { SheetButtons } from "../parts";

import type { Epic, WorkItem } from "@/api/portal/hooks/work";
import { Button } from "@/components/ui/button";
import { DateField } from "@/components/ui/date-field";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import type { PickSource } from "@/lib/picker";
import { epicItem, epicSource } from "./epicSource";
import { usePeople } from "./usePeople";
import { dayFromNow, sayDay, short } from "./workWords";

// Small windows that change one fact of an item or an epic from wherever it is
// shown: who does it, when it is due, which epic it is in.

interface FactProps<V> {
  title: string;
  about: string;
  busy: boolean;
  failure?: string;
  onSave: (value: V) => void;
  onClose: () => void;
}

const nextMonday = () => dayFromNow((8 - new Date().getDay()) % 7 || 7);
const QUICK: [string, () => string][] = [["Today", () => dayFromNow(0)], ["Tomorrow", () => dayFromNow(1)], ["Next Monday", nextMonday]];

/** The days people mean most. */
export function QuickDays({ onChoose }: { onChoose: (day: string) => void }) {
  return <div className="flex flex-wrap gap-2">{QUICK.map(([label, day]) => <Button key={label} type="button" variant="outline" onClick={() => onChoose(day())}>{label}</Button>)}</div>;
}

const failed = (text?: string) => text && <Note tone="error" title="Your change could not be saved">{text}</Note>;

function PickSheet({ title, about, label, busy, failure, source, known, value, none, onSave, onClose }: FactProps<string> & {
  label: string;
  source: PickSource;
  known?: Parameters<typeof PickOneField>[0]["known"];
  value: string | null;
  /** The answer that leaves it empty: "Unassigned". */
  none?: string;
}) {
  return (
    <Sheet
      open
      kind="small"
      title={title}
      about={about}
      dirty={false}
      busy={busy}
      onClose={onClose}
      failure={failed(failure)}
      footer={<><Button type="button" variant="outline" disabled={busy} onClick={onClose}>Cancel</Button>{none && value && <Button type="button" variant="outline" disabled={busy} onClick={() => onSave("")}>{none}</Button>}</>}
    >
      <PickOneField label={label} help="Your selection is saved immediately." source={source} known={known} value={value} onChange={(id) => { if (id && id !== value) onSave(id); }} />
    </Sheet>
  );
}

/** Chooses one of the people on the team. */
export function PersonSheet({ project, value, ...props }: FactProps<string> & { project: string; value?: string }) {
  const { source } = usePeople(project);
  return <PickSheet {...props} label="Assignee" none="Unassigned" source={source} known={value ? [{ id: value, name: value, email: value }] : []} value={value || null} />;
}

export function EpicSheet({ epics, value, ...props }: FactProps<string> & { epics: Epic[]; value: string }) {
  return <PickSheet {...props} label="Epic" source={epicSource(epics, { adding: true })} known={epics.map((e) => epicItem(e))} value={value} />;
}

export interface Dates {
  start: string;
  due: string;
}

/** That something would start after it is due. */
export const startAfter = (due: string) => (start: string) => (start && due && start > due ? `The start date is after the due date, ${sayDay(due)}.` : "");

/** The start and the due date of an item or an epic, which move together in one change (#3591). */
export function DaySheet({ title, about, value, ongoing = false, note, busy, failure, onSave, onClose }: FactProps<Dates> & {
  value: Partial<Dates>;
  /** An epic without an end: it has a start alone. */
  ongoing?: boolean;
  /** What the day means for the rest, such as that it is after the epic. */
  note: (day: string) => string;
}) {
  const { start: from = "", due: until = "" } = value;
  const [start, setStart] = useState(from);
  const [due, setDue] = useState(until);
  const said = due && note(due);
  return (
    <Sheet
      open
      kind="small"
      title={title}
      about={about}
      dirty={start !== from || due !== until}
      busy={busy}
      onClose={onClose}
      onSubmit={() => onSave({ start, due })}
      failure={failed(failure)}
      footer={<SheetButtons busy={busy} onClose={onClose}>Save</SheetButtons>}
    >
      <DateField label="Start date" value={start} onChange={setStart} check={startAfter(due)} />
      {!ongoing && <><DateField label="Due date" value={due} onChange={setDue} /><QuickDays onChoose={setDue} /></>}
      {said && <p role="status" className="text-warn">{said}</p>}
    </Sheet>
  );
}

/** That a day lies after the epic it belongs to. */
export function afterEpic(epic: Epic | undefined) {
  return (day: string) => (epic?.due && day > epic.due ? `This is after the due date of “${short(epic.title)}”, ${sayDay(epic.due)}.` : "");
}

/** Which items of an epic are due after a day. */
export function laterThan(items: WorkItem[]) {
  return (day: string) => {
    const later = items.filter((x) => x.state !== "closed" && x.due && x.due > day);
    if (later.length === 0) return "";
    const named = later.slice(0, 3).map((x) => x.reference).join(", ");
    return `${later.length} ${later.length === 1 ? "item is" : "items are"} due later: ${named}${later.length > 3 ? ` and ${later.length - 3} more` : ""}.`;
  };
}
