import type { ReactNode } from "react";

import type { AttributeDefinition } from "@/api/portal/hooks/attributes";
import type { ClosedDays } from "@/api/portal/hooks/logs";
import { AttributeField } from "@/components/attributes/AttributeFields";
import type { Draft, DraftEntry } from "@/components/attributes/attributeDraft";
import { DateField } from "@/components/ui/date-field";
import { TextField } from "@/components/ui/text-field";
import { today } from "../work/workWords";
import { dayName, sayClosedDays } from "./closedWords";

export const NOTE_MAX = 1_000;

interface Props {
  /** What the entry is recorded on. */
  on: ReactNode;
  fields: AttributeDefinition[];
  draft: Draft;
  onField: (field: string, entries: DraftEntry[]) => void;
  /** The field that the server refused, "day" and "note" among them, and why. */
  refused?: { field: string; text: string };
  day: string;
  /** The days that are closed here. */
  closed?: ClosedDays;
  onDay: (day: string) => void;
  person: ReactNode;
  note: string;
  onNote: (note: string) => void;
}

function whyNotThen(day: string, closed?: ClosedDays): string {
  if (day > today()) return "Select today or an earlier day.";
  return closed && day <= closed.up_to ? `This day is closed. Select a day after ${dayName(closed.up_to)}.` : "";
}

/** Only what can still be chosen, and what the entry holds already. */
const offered = (f: AttributeDefinition, chosen?: string): AttributeDefinition => ({ ...f, multiple: false, options: f.options?.filter((o) => !o.retired || o.key === chosen) });

/** The fields of an entry: what it is on, those of its log, the day, the person and a note. */
export function EntryFields({ on, fields, draft, onField, refused, day, closed, onDay, person, note, onNote }: Props) {
  const errorOf = (field: string) => (refused?.field === field ? refused.text : undefined);
  return (
    <>
      {on}
      {fields.map((f) => <AttributeField key={f.key} attribute={offered(f, draft[f.key]?.[0]?.text)} entries={draft[f.key] ?? []} error={errorOf(f.key)} onChange={(entries) => onField(f.key, entries)} />)}
      <div className="grid items-start gap-5 sm:grid-cols-2">
        <DateField label="Day" required value={day} onChange={onDay} help={closed && sayClosedDays(closed)} check={(d) => whyNotThen(d, closed)} error={errorOf("day")} />
        {person}
      </div>
      <TextField label="Note" value={note} max={NOTE_MAX} onChange={onNote} error={errorOf("note")} />
    </>
  );
}
