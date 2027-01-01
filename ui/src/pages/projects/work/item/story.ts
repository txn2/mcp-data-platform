import { readEntryHistory, type SaidValue } from "@/api/portal/hooks/logs";
import { readWorkVersion, type Epic, type WorkChange, type WorkState } from "@/api/portal/hooks/work";
import { did, type Actor, type HistoryEntry, type SentencePart } from "@/lib/discussion";
import { sayBoth, sayDay, short, stateOf } from "../workWords";

// The history of a work item or an epic (#3320, #3321).

export interface Told {
  id: string;
  epic: boolean;
  epics: Epic[];
  whoIs: (email: string, agent?: boolean) => Actor;
}

type Said = Pick<HistoryEntry, "kind" | "did" | "what" | "before" | "after" | "read">;

const STATUS: Record<string, string> = { open: "reopened the epic", closed: "closed the epic", active: "reactivated the epic", archived: "archived the epic" };

const day = (value: string) => (value ? sayDay(value) : "");

/** A start and a due date, as a change of both has them: "2027-01-04/2027-01-15". */
export function datesOf(value: string): { start: string; due: string } {
  const [start = "", due = ""] = value.split("/");
  return { start, due };
}

function datesSaid({ from, to }: WorkChange): Said {
  const [before, after] = [datesOf(from), datesOf(to)];
  const words = (): SentencePart[] => {
    if (!after.start && !after.due) return did`removed the start date and the due date`;
    if (!after.start) return did`set the due date to ${day(after.due)} and removed the start date`;
    if (!after.due) return did`set the start date to ${day(after.start)} and removed the due date`;
    return did`set the start date to ${day(after.start)} and the due date to ${day(after.due)}`;
  };
  return { kind: "field", did: words(), what: "dates", before: sayBoth(before), after: sayBoth(after) };
}

function textSaid({ from, to }: WorkChange, { id }: Told, what: "title" | "description"): Said {
  const part = what === "title" ? "title" : "body";
  const read = () => Promise.all([readWorkVersion(id, from), readWorkVersion(id, to)]).then(([a, b]) => ({ before: a[part], after: b[part] }));
  return { kind: "field", did: did`changed the ${what}`, what, read };
}

function personSaid({ from, to }: WorkChange, { epic, whoIs }: Told): Said {
  const name = (email: string) => (email ? (whoIs(email).you ? "You" : whoIs(email).name || email) : "");
  const words = (): SentencePart[] => {
    if (!to) return epic ? did`removed the owner` : did`removed the assignee`;
    const said = name(to) === "You" ? "you" : name(to);
    return epic ? did`made ${said} the owner` : did`assigned it to ${said}`;
  };
  return { kind: "field", did: words(), what: "person", before: name(from), after: name(to) };
}

const sayAll = (values: SaidValue[]) => values.map((v) => `${v.label}: ${v.text}`).join(", ");

/** The values of an entry before and after a change (#3712): the change of it that is nearest in time. */
async function entryChange(entry: string, at: string): Promise<{ before: string; after: string }> {
  const { changes } = await readEntryHistory(entry);
  const far = (c: { at: string }) => Math.abs(Date.parse(c.at) - Date.parse(at));
  const [first, ...rest] = changes;
  if (!first) return { before: "", after: "" };
  const { was, now } = rest.reduce((best, c) => (far(c) < far(best) ? c : best), first);
  return { before: sayAll(was), after: sayAll(now) };
}

/** What each change says. Anything the server adds later is said plainly. */
const SAY: Record<string, (c: WorkChange, told: Told) => Said> = {
  work_created: () => ({ kind: "state", did: did`created this work item` }),
  epic_created: () => ({ kind: "state", did: did`created this epic` }),
  work_state: ({ from, to }) => ({ kind: "state", did: did`moved it to ${stateOf(to as WorkState).title}`, what: "state", before: stateOf(from as WorkState).title, after: stateOf(to as WorkState).title }),
  epic_status: ({ to }) => ({ kind: "state", did: did`${STATUS[to] ?? "changed the status"}` }),
  work_archived: () => ({ kind: "state", did: did`archived it` }),
  work_restored: () => ({ kind: "state", did: did`restored it from the archive` }),
  work_assigned: personSaid,
  epic_owner: personSaid,
  work_due: ({ from, to }) => ({ kind: "field", did: to ? did`set the due date to ${day(to)}` : did`removed the due date`, what: "day", before: day(from), after: day(to) }),
  work_start: ({ from, to }) => ({ kind: "field", did: to ? did`set the start date to ${day(to)}` : did`removed the start date`, what: "start", before: day(from), after: day(to) }),
  work_dates: datesSaid,
  work_moved: ({ from, to }, { epics }) => {
    const name = (id: string) => epics.find((e) => e.id === id || e.reference === id)?.title ?? "a deleted epic";
    return { kind: "field", did: did`moved it to the epic ${short(name(to))}`, what: "epic", before: name(from), after: name(to) };
  },
  work_renamed: (c, told) => textSaid(c, told, "title"),
  epic_renamed: (c, told) => textSaid(c, told, "title"),
  work_described: (c, told) => textSaid(c, told, "description"),
  epic_described: (c, told) => textSaid(c, told, "description"),
  // The values are only in the history of one that a log is compared with (#3713).
  attribute_changed: ({ to, before, after }) => ({ kind: "field", did: did`changed ${to}`, ...((before !== undefined || after !== undefined) && { before, after }) }),
  log_entry_added: ({ to }) => ({ kind: "field", did: did`recorded an entry in ${to}` }),
  log_entry_changed: (c) => ({ kind: "field", did: did`changed an entry in ${c.to}`, ...(c.entry && { read: () => entryChange(c.entry!, c.at) }) }),
  log_entry_removed: ({ to }) => ({ kind: "field", did: did`deleted an entry in ${to}` }),
};
SAY.epic_due = SAY.work_due!;
SAY.epic_start = SAY.work_start!;
SAY.epic_dates = datesSaid;

export function changesOf(history: WorkChange[] = [], told: Told): HistoryEntry[] {
  return history.map((c, i) => ({
    id: `change-${c.at}-${i}`,
    at: c.at,
    who: told.whoIs(c.actor, c.agent),
    ...(SAY[c.action]?.(c, told) ?? { kind: "field", did: did`changed it` }),
  }));
}
