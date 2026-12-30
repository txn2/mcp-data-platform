import { useState } from "react";

import { changedSince, refusedField, toastWithUndo } from "@/api/changes";
import type { AttributeDefinition } from "@/api/portal/hooks/attributes";
import { useEntryChanges, useLogged, useLogs, type Log, type LogEntry, type EntryPatch, type LoggedOn } from "@/api/portal/hooks/logs";
import type { Draft } from "@/components/attributes/attributeDraft";
import { nameOf, sayEntry } from "@/components/logs/logWords";
import { useMe } from "../work/usePeople";
import { capital, nearDay, short, today } from "../work/workWords";
import { backTo, draftOf, fieldsOf, isUnseen, patchOf, valuesOf } from "./entryDraft";
import { keepChoices, lastChoices, lastLog } from "./lastChoices";
import { ofEntry, type Target } from "./targets";

export interface EntryStart {
  /** What it is recorded on. Left out where the form asks. */
  on?: Target;
  /** The entry that is changed. */
  entry?: LogEntry;
}

/** Which log the form is for: the one that was chosen, else the last one used here, else the first. */
function logFor(offered: Log[], chosen: string | undefined): Log | undefined {
  const by = (key: string | undefined) => offered.find((l) => l.key === key);
  return by(chosen) ?? by(lastLog()) ?? offered[0];
}

const offeredIn = (logs: Log[], here: LoggedOn | undefined) => logs.filter((l) => here?.recordable.includes(l.key));

/** The server starts a refusal with the name of the field, which stands over it already. */
const withoutName = (text: string, label = "") => (label && text.startsWith(`${label}: `) ? capital(text.slice(label.length + 2)) : text);

function refusalOf(error: Error | null, labels: Map<string, string>): { field: string; text: string } | undefined {
  const field = error ? refusedField(error) : "";
  return error && field && !changedSince(error) ? { field, text: withoutName(error.message, labels.get(field)) } : undefined;
}

const OWN = new Set(["day", "note", "person"]);

/** What went wrong and belongs to no field. */
function failureOf(error: Error | null, refused: { field: string } | undefined, known: Map<string, string>): string {
  if (!error || (refused && (known.has(refused.field) || OWN.has(refused.field)))) return "";
  if (changedSince(error)) return "Someone changed this entry since you opened it. Close it and open it again to see the latest values.";
  return `The entry could not be saved. ${capital(error.message)}`;
}

const placeOf = (e: LogEntry) => e.on.reference ?? short(e.on.title, 40);

/** What is typed. */
interface Boxes {
  on?: Target;
  log?: string;
  drafts: Record<string, Draft>;
  day: string;
  person: string;
  note: string;
}

const holding = (e: LogEntry): Boxes => ({ on: ofEntry(e), log: e.log, drafts: { [e.log]: draftOf(e) }, day: e.day, person: e.person.email, note: e.note });

/** A field for Leads is not filled in where the reader is none. */
function allowedIn(here: LoggedOn | undefined, log: string, fields: AttributeDefinition[]): AttributeDefinition[] {
  const allowed = here?.fields?.[log];
  return allowed ? fields.filter((f) => allowed.includes(f.key)) : fields;
}

/** The log that is filled in, with the fields this reader fills in here and what is in them. */
function filling(boxes: Boxes, logs: Log[], here: LoggedOn | undefined, entry?: LogEntry) {
  const offered = offeredIn(logs, here);
  const log = entry ? logs.find((l) => l.key === entry.log) : logFor(offered, boxes.log);
  const key = entry?.log ?? log?.key ?? "";
  return { offered, log, key, fields: allowedIn(here, key, fieldsOf(log, entry)).filter((f) => !isUnseen(entry, f.key)), draft: boxes.drafts[key] ?? (log ? lastChoices(log) : {}), forOthers: Boolean(here?.for_others.includes(key)) };
}

type Filling = ReturnType<typeof filling>;

function patchFor(entry: LogEntry, { on, day, note, person }: Boxes, { fields, draft }: Filling): EntryPatch {
  return {
    values: patchOf(fields, draft, entry), day, note: note.trim(), base_version: entry.version,
    ...(person !== entry.person.email && { person }), ...(on && on.id !== entry.on.id && { kind: on.kind, id: on.id }),
  };
}

const undoing = (was: LogEntry, now: LogEntry): EntryPatch => ({ values: backTo(was, now), day: was.day, note: was.note, person: was.person.email, kind: was.on.kind, id: was.on.id, base_version: now.version });

/** The entry as it is typed, and saving it. */
export function useEntryForm({ on: at, entry }: EntryStart, onClose: () => void) {
  const me = useMe();
  const logs = useLogs();
  const [boxes, setBoxes] = useState<Boxes>(() => (entry ? holding(entry) : { on: at, drafts: {}, day: today(), person: me, note: "" }));
  const [touched, setTouched] = useState(false);
  const [twins, setTwins] = useState<LogEntry[]>([]);
  const { on, day, note } = boxes;
  const here = useLogged(on?.kind ?? "project", on?.id ?? "", on !== undefined);
  const { add, change, remove, reread } = useEntryChanges();
  const now = filling(boxes, logs, here.data, entry);
  const { log, key, fields, draft } = now;
  // Whoever records only for themselves is the person, whatever was chosen for another log.
  const who = now.forOthers || entry ? boxes.person : me;
  const labels = new Map(fields.map((f) => [f.key, f.label]));
  const { error } = entry ? change : add;
  const refused = refusalOf(error, labels);

  // A refusal is of what was sent, and goes when that changes.
  const set = (part: Partial<Boxes>) => { setTouched(true); setTwins([]); add.reset(); change.reset(); setBoxes((b) => ({ ...b, ...part })); };

  const recorded = (made: LogEntry) => {
    if (log) keepChoices(log, draft);
    onClose();
    toastWithUndo(`${sayEntry(made)} logged on ${placeOf(made)} for ${nearDay(made.day)}`, () => remove.mutateAsync(made.id), reread);
  };
  const record = (again = false) => {
    if (!on || !key) return;
    add.mutate({ entry: { log: key, kind: on.kind, id: on.id, person: who, day, note: note.trim(), values: valuesOf(fields, draft) }, again }, {
      onSuccess: ({ entries: [made], existing }) => (made ? recorded(made) : setTwins(existing)),
    });
  };
  const save = () => {
    if (!entry) return record();
    change.mutate({ id: entry.id, patch: patchFor(entry, boxes, now) }, {
      onSuccess: (saved) => {
        onClose();
        toastWithUndo("Entry changed", () => change.mutateAsync({ id: entry.id, patch: undoing(entry, saved) }), reread);
      },
    });
  };

  return {
    ...boxes, ...now, here, who, refused, touched, twins, set,
    setField: (field: string, entries: Draft[string]) => set({ drafts: { ...boxes.drafts, [key]: { ...draft, [field]: entries } } }),
    known: entry && { id: entry.person.email, name: nameOf(entry.person), email: entry.person.email },
    failure: failureOf(error, refused, labels), busy: add.isPending || change.isPending, save, again: () => record(true), dropTwins: () => setTwins([]),
  };
}

export type EntryForm = ReturnType<typeof useEntryForm>;
