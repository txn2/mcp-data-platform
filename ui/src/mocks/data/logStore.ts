import type { AttributeDefinition, AttributeType, Money } from "@/api/portal/hooks/attributes";
import { LOG_TARGETS, type Amount, type Budget, type ClosedDays, type EntryChange, type EntryOn, type EntryPatch, type EntryValue, type EntryValueOf, type Log, type LogEntry, type Logged, type LogTarget, type NewEntry, type ProjectLog, type SaidValue } from "@/api/portal/hooks/logs";
import { minutesOf, sayMinutes } from "@/components/attributes/duration";
import { sayNumber } from "@/lib/values";
import { budgets, changeItem, groups, groupViews } from "./attributeStore";
import { ago, DANA, isAnalyst, LEE, ME, roleOf, store } from "./projectStore";
import { mockDirectoryUsers } from "./users";
import { day, epics, findEpic, findItem, items } from "./workStore";

// The logs of the mock portal and what is recorded in them, as
// internal/project/worklog answers them. It starts without any, which is a
// deployment that has none; seedLogs fills it.

export interface StoredEntry {
  id: string;
  log: string;
  kind: LogTarget;
  item: string;
  person: string;
  day: string;
  note: string;
  values: Record<string, EntryValueOf>;
  by: string;
  by_agent: boolean;
  version: number;
  created_at: string;
  updated_at: string;
  changes: EntryChange[];
}

export const logs: Log[] = [];
export let entries: StoredEntry[] = [];
const chosen = new Map<string, boolean>();
let next = 1;

const BUDGET = { key: "work-budget", attribute: "hours-budget" };
export const BUDGET_REF = `${BUDGET.key}.${BUDGET.attribute}`;
export const SUMS: AttributeType[] = ["duration", "number", "whole_number", "money"];

export const field = (key: string, label: string, type: AttributeType, more: Partial<AttributeDefinition> = {}): AttributeDefinition => ({ id: `atr_log_${key}`, key, label, type, visibility: "readers", multiple: false, required: false, options: [], ...more });
export const options = (...labels: string[]) => labels.map((label) => ({ key: label.toLowerCase().replace(/ /g, "-"), label, aliases: [] }));

const LOGS: Log[] = [
  {
    key: "time", label: "Time", description: "Hours worked, for the monthly reports to clients.", on: [...LOG_TARGETS], every_project: true, others: "leads", position: 0,
    fields: [field("hours", "Hours", "duration", { required: true }), field("activity", "Activity", "choice", { required: true, options: options("Build", "Design", "Meeting", "Support") })],
    budget: { field: "hours", attribute: BUDGET_REF, label: "Hours budget" },
  },
  {
    key: "visits", label: "Site visits", description: "Trips to a store, with the distance and what they cost.", on: ["work_item"], every_project: false, others: "members", position: 1,
    fields: [field("distance", "Distance", "number", { unit: "miles", required: true }), field("cost", "Travel cost", "money", { currency: "USD", visibility: "managers" }), field("photos", "Photos", "link")],
    budget: null,
  },
  {
    key: "contact", label: "Client contact", description: "Calls and meetings with a client.", on: ["project", "epic"], every_project: false, others: "leads", position: 2,
    fields: [field("kind", "Kind", "choice", { required: true, options: options("Call", "Email", "Meeting") }), field("answered", "Answered", "yes_no"), field("summary", "Summary", "text")],
    budget: null,
  },
];

/** What one entry in the seed is: the item, who, how many days ago, the values, and a note. */
export type Seed = [log: string, kind: LogTarget, item: string, person: string, days: number, values: Record<string, EntryValueOf>, note?: string, agent?: boolean];
const time = (item: string, person: string, days: number, hours: number, activity: string, note = "", agent = false): Seed => ["time", "work_item", item, person, days, { hours, activity }, note, agent];
const LEFT = "omar.reyes@example.com";
const SEED: Seed[] = [
  time("kp_wi_26", ME, 0, 90, "build", "Text goes out with the right link now", true),
  time("kp_wi_26", ME, 1, 60, "meeting", "Went through the wording with the store managers"),
  time("kp_wi_26", ME, 1, 90, "build"),
  time("kp_wi_26", ME, 4, 120, "build", "", true),
  time("kp_wi_26", ME, 7, 150, "build"),
  time("kp_wi_26", DANA, 9, 120, "build", "", true),
  time("kp_wi_26", ME, 13, 90, "build"),
  time("kp_wi_26", ME, 16, 120, "meeting", "", true),
  time("kp_wi_26", LEFT, 20, 180, "design"),
  time("kp_wi_26", ME, 22, 60, "support"),
  time("kp_wi_28", DANA, 2, 240, "build"),
  time("kp_wi_28", DANA, 3, 60, "meeting"),
  time("kp_wi_25", ME, 0, 45, "support"),
  time("kp_wi_25", ME, 8, 120, "build"),
  time("kp_wi_35", ME, 1, 75, "meeting"),
  time("kp_wi_38", DANA, 5, 180, "build"),
  ["time", "epic", "kp_ep_booking", LEE, 6, { hours: 120, activity: "meeting" }, "Planned the launch"],
  ["time", "project", "prj_web", ME, 10, { hours: 60, activity: "meeting" }],
  ["visits", "work_item", "kp_wi_29", LEE, 3, { distance: 21, cost: { amount: 185, currency: "USD" } }, "The printer needs another proof"],
  ["visits", "work_item", "kp_wi_29", LEE, 12, { distance: 14.5, cost: { amount: 60.5, currency: "EUR" }, photos: "https://photos.example.com/stores" }],
];

const refsOf = (kind: LogTarget, id: string) => (kind === "project" ? store.get(id) && { project: id } : kind === "epic" ? findEpic(undefined, id) : findItem(undefined, id));

export function resetLogs() {
  logs.length = 0;
  entries = [];
  chosen.clear();
  closedDays.clear();
  budgets.clear();
  next = 1;
  const at = groups.findIndex((g) => g.key === BUDGET.key);
  if (at >= 0) groups.splice(at, 1);
}

/** Three unlike logs, entries of several people, and budgets on the website, an epic and a work item. */
export function seedLogs() {
  resetLogs();
  logs.push(...structuredClone(LOGS));
  groups.push({
    id: "agr_budget", key: BUDGET.key, label: "Budget", description: "", visibility: "readers", kinds: ["project", "epic", "work_item"], on_every_project: true, on_every_epic: true, on_every_work_item: true,
    attributes: [{ id: "atr_hoursbudget", key: BUDGET.attribute, label: "Hours budget", type: "duration", visibility: "readers" }],
  });
  const budget = (kind: LogTarget, id: string, hours: string) => changeItem(kind, id, { attributes: { [BUDGET.key]: { [BUDGET.attribute]: hours } }, quiet: true });
  budget("project", "prj_web", "60h");
  budget("epic", "kp_ep_booking", "40h");
  budget("work_item", "kp_wi_28", "2h");
  budgets.add(BUDGET_REF);
  chosen.set("prj_web:visits", true);
  addSeed(SEED);
}

/** More logs and entries than the browser tests have, for the mockups. */
/** What is closed, by project and log (#3737). */
export const closedDays = new Map<string, ClosedDays>();
const above = (project: string): string[] => { const up = store.get(project)?.summary.parent_id; return [project, ...(up ? above(up) : [])]; };
/** A close covers the sub-projects: the latest day of the project and those above it. */
export const closedFor = (project: string, log: string) => above(project).flatMap((p) => closedDays.get(`${p}:${log}`) ?? []).sort((a, b) => b.up_to.localeCompare(a.up_to))[0];
export const closeDays = (project: string, log: string, up_to: string, by = ME) => void closedDays.set(`${project}:${log}`, { up_to, by: personOf(by), at: new Date().toISOString() });

export function seedMoreLogs(more: Log[], seed: Seed[], on: [project: string, log: string][]) {
  logs.push(...more);
  for (const [project, log] of on) chosen.set(`${project}:${log}`, true);
  addSeed(seed);
}

function addSeed(seed: Seed[]) {
  entries = [...entries, ...seed.map(([log, kind, item, person, days, values, note = "", by_agent = false]) => ({
    id: `ent_${next++}`, log, kind, item, person, day: day(-days), note, values, by: person, by_agent, version: 1, created_at: ago(days * 1440 + 5), updated_at: ago(days * 1440 + 5), changes: [],
  }))];
}

const personOf = (email: string) => {
  const u = mockDirectoryUsers.find((x) => x.email === email);
  return { email, name: u ? `${u.first_name} ${u.last_name}` : "" };
};

export const opens = (project: string) => store.has(project) && (!isAnalyst() || project !== "prj_signs");
export const leads = (project: string) => { const s = store.get(project); return s !== undefined && roleOf(s) === "lead"; };
const writes = (project: string) => { const s = store.get(project); return s !== undefined && roleOf(s) !== "viewer"; };
export const projectOf = (kind: LogTarget, id: string): string => refsOf(kind, id)?.project ?? "";

const isArchived = (kind: LogTarget, id: string) => {
  if (kind === "project") return store.get(id)?.summary.status === "archived";
  return kind === "epic" ? findEpic(undefined, id)?.status === "archived" : Boolean(findItem(undefined, id)?.archived_at);
};

export function isOn(log: Log, project: string): boolean {
  if (log.every_project) return true;
  const own = chosen.get(`${project}:${log.key}`);
  const above = store.get(project)?.summary.parent_id;
  return own ?? (above ? isOn(log, above) : false);
}

export const logOf = (key: string) => logs.find((l) => l.key === key);

export const readable = (log: Log, project: string): AttributeDefinition[] => log.fields.filter((f) => f.visibility === "readers" || leads(project));

/** The logs as anyone reads them, one that was turned off with its entries among them: the fields in use that they may see somewhere. */
export function logsRead(): Log[] {
  const open = [...store.keys()].filter(opens);
  const near = (l: Log) => open.filter((p) => isOn(l, p) || entries.some((e) => e.log === l.key && projectOf(e.kind, e.item) === p));
  return logs.filter((l) => near(l).length > 0).map(({ entries: _entries, ...l }) => ({ ...l, ...(!l.every_project && { projects: open.filter((p) => isOn(l, p)) }), fields: l.fields.filter((f) => !f.retired && (f.visibility === "readers" || near(l).some(leads))) }));
}

export const projectLogs = (project: string): ProjectLog[] => logs.map((l) => ({ log: l.key, label: l.label, description: l.description, on: l.on, every_project: l.every_project, is_on: isOn(l, project), closed: closedFor(project, l.key) }));
export const turnLog = (project: string, log: string, on: boolean) => void chosen.set(`${project}:${log}`, on);

/* Values and what they add up to. */

export function sayValue(f: AttributeDefinition, v: EntryValueOf): string {
  if (typeof v === "object") return `${Number(v.amount).toFixed(2)} ${v.currency}`;
  if (f.type === "duration") return sayMinutes(Number(v));
  if (f.type === "yes_no") return v ? "Yes" : "No";
  if (f.type === "choice") return f.options?.find((o) => o.key === v)?.label ?? String(v);
  return typeof v === "number" ? sayNumber(v) + (f.unit ? ` ${f.unit}` : "") : String(v);
}

const numberOf = (v: EntryValueOf) => Number(typeof v === "object" ? v.amount : v);
const currencyOf = (v: EntryValueOf | undefined) => (typeof v === "object" ? v.currency : "");

/** The sum of a field, one for each currency. */
export function sumOf(f: AttributeDefinition, rows: StoredEntry[]): Amount[] {
  const held = rows.filter((e) => e.values[f.key] !== undefined);
  return [...new Set(held.map((e) => currencyOf(e.values[f.key])))].sort().map((currency) => {
    const value = held.filter((e) => currencyOf(e.values[f.key]) === currency).reduce((n, e) => n + numberOf(e.values[f.key]!), 0);
    return { field: f.key, label: f.label, type: f.type, value, text: sayValue(f, currency ? { amount: value, currency } : value), ...(currency && { currency }) };
  });
}

function totalsOf(log: Log, rows: StoredEntry[]): Amount[] {
  const projects = [...new Set(rows.map((e) => projectOf(e.kind, e.item)))];
  // A field for Leads only is left out of a figure over a project where the reader is none.
  return log.fields.filter((f) => SUMS.includes(f.type) && (f.visibility === "readers" || projects.every(leads))).flatMap((f) => sumOf(f, rows));
}

export const within = (project: string): string[] => [project, ...[...store.values()].filter((s) => s.summary.parent_id === project && opens(s.summary.id)).flatMap((s) => within(s.summary.id))];

/** What is recorded on something, and on what is under it. */
export function entriesUnder(kind: LogTarget, id: string): StoredEntry[] {
  const open = entries.filter((e) => opens(projectOf(e.kind, e.item)));
  if (kind === "project") {
    const all = within(id);
    return open.filter((e) => all.includes(projectOf(e.kind, e.item)));
  }
  if (kind === "epic") return open.filter((e) => e.item === id || (e.kind === "work_item" && findItem(undefined, e.item)?.epic === id));
  return open.filter((e) => e.item === id);
}

export const loggedOf = (rows: StoredEntry[]): Logged[] => logs.flatMap((log) => {
  const mine = rows.filter((e) => e.log === log.key);
  return mine.length > 0 ? [{ log: log.key, label: log.label, count: mine.length, totals: totalsOf(log, mine) }] : [];
});

const amount = (label: string, value: number): Amount => ({ field: "hours", label, type: "duration", value, text: sayMinutes(value) });

function budgetMinutes(kind: LogTarget, id: string): number | undefined {
  const text = groupViews(kind, id).find((g) => g.key === BUDGET.key)?.attributes[0]?.values[0]?.text;
  return text === undefined ? undefined : (minutesOf(text) ?? undefined);
}

export function budgetOf(kind: LogTarget, id: string): Budget | undefined {
  const minutes = budgetMinutes(kind, id);
  const log = logs.find((l) => l.budget?.attribute === BUDGET_REF);
  if (minutes === undefined || !log?.budget) return undefined;
  const [f, rows] = [log.budget.field, entriesUnder(kind, id).filter((e) => e.log === log.key)];
  const used = rows.reduce((n, e) => n + numberOf(e.values[f] ?? 0), 0);
  const given = kind === "epic" ? items.filter((x) => x.epic === id).reduce((n, x) => n + (budgetMinutes("work_item", x.id) ?? 0), 0) : 0;
  return {
    attribute: BUDGET_REF, label: log.budget.label, of: kind, budget: amount("Hours budget", minutes), used: amount("Hours", used), percent: Math.round((used / minutes) * 100),
    ...(used > minutes ? { over: amount("Hours", used - minutes) } : { left: amount("Hours", minutes - used) }), ...(given > 0 && { given_out: amount("Hours budget", given) }),
  };
}

/** What a list, a card or a page says of something: each log with entries, and the one with the budget. */
export function loggedOn(kind: LogTarget, id: string): Logged[] {
  const logged = loggedOf(entriesUnder(kind, id));
  const budget = budgetOf(kind, id);
  const log = budget && logs.find((l) => l.budget);
  if (!log) return logged;
  return logged.some((l) => l.log === log.key) ? logged.map((l) => (l.log === log.key ? { ...l, budget } : l)) : [{ log: log.key, label: log.label, count: 0, totals: [], budget }, ...logged];
}

export function recordable(kind: LogTarget, id: string): Log[] {
  const project = projectOf(kind, id);
  return writes(project) && !isArchived(kind, id) ? logs.filter((l) => l.on.includes(kind) && isOn(l, project)) : [];
}
export const forOthers = (kind: LogTarget, id: string) => recordable(kind, id).filter((l) => l.others === "members" || leads(projectOf(kind, id)));
export const isShelved = isArchived;

function onOf(e: StoredEntry): EntryOn {
  const project = projectOf(e.kind, e.item);
  const name = store.get(project)?.summary.name ?? "";
  if (e.kind === "project") return { kind: e.kind, id: e.item, title: name, project: { id: project, name }, url: `/portal/projects/${project}` };
  const x = e.kind === "epic" ? findEpic(undefined, e.item)! : findItem(undefined, e.item)!;
  const reference = `${store.get(project)?.key ?? "PRJ"}-${x.number}`;
  return { kind: e.kind, id: e.item, reference, title: x.title, project: { id: project, name }, url: `/portal/projects/${project}/work/${reference}` };
}

function valuesOf(e: StoredEntry): EntryValue[] {
  const log = logOf(e.log)!;
  return readable(log, projectOf(e.kind, e.item)).flatMap((f) => {
    const value = e.values[f.key];
    return value === undefined ? [] : [{ field: f.key, label: f.label, type: f.type, value, text: sayValue(f, value) }];
  });
}

export function entryView(e: StoredEntry): LogEntry {
  const project = projectOf(e.kind, e.item);
  const archived = isArchived(e.kind, e.item);
  const { id, log, day: on, note, by_agent, version, created_at, updated_at } = e;
  const closed = on <= (closedFor(project, log)?.up_to ?? "");
  return {
    id, log, log_label: logOf(log)?.label ?? log, on: onOf(e), person: personOf(e.person), day: on, note, values: valuesOf(e), by: personOf(e.by), by_agent, version, created_at, updated_at,
    can_change: !archived && !closed && writes(project) && (e.person === ME || leads(project)), ...(archived && { archived }), ...(closed && { closed }),
  };
}

export const newestFirst = (a: StoredEntry, b: StoredEntry) => b.day.localeCompare(a.day) || b.created_at.localeCompare(a.created_at);

/* Changes. */

/** A value as it is kept, or why it is refused. */
function kept(f: AttributeDefinition, v: EntryValueOf): EntryValueOf | string[] {
  if (f.type === "duration") {
    const minutes = typeof v === "number" ? v : minutesOf(String(v));
    return minutes === null || minutes <= 0 ? [`${f.label}: write it as 1h 30m, 1.5h, 90m or 1:30`] : minutes;
  }
  if (f.type === "money") return { amount: Number((v as Money).amount), currency: (v as Money).currency };
  if (f.type === "number" || f.type === "whole_number") return Number(v);
  if (f.type === "person" || f.type === "link") return typeof v === "object" && "value" in v ? String((v as unknown as { value: string }).value) : v;
  return v;
}

export interface Refused {
  detail: string;
  field?: string;
}

/** The values with what was sent, or the first that is refused. */
function filled(log: Log, now: Record<string, EntryValueOf>, sent: Record<string, EntryValueOf | null>): Record<string, EntryValueOf> | Refused {
  const values = { ...now };
  for (const [key, v] of Object.entries(sent)) {
    const f = log.fields.find((x) => x.key === key && !x.retired);
    if (!f) return { detail: `${log.label} has no field "${key}"`, field: key };
    if (v === null) delete values[key];
    else {
      const as = kept(f, v);
      if (Array.isArray(as)) return { detail: as[0]!, field: key };
      values[key] = as;
    }
  }
  const missing = log.fields.find((f) => f.required && !f.retired && values[f.key] === undefined);
  return missing ? { detail: `${missing.label} is required`, field: missing.key } : values;
}
export const isRefused = (x: object): x is Refused => "detail" in x && typeof (x as Refused).detail === "string";

function noted(e: Pick<StoredEntry, "kind" | "item" | "log" | "id">, action: string) {
  const x = e.kind === "epic" ? findEpic(undefined, e.item) : e.kind === "work_item" ? findItem(undefined, e.item) : undefined;
  if (x) x.history = [...x.history, { action, actor: ME, agent: false, from: "", to: logOf(e.log)?.label ?? "", at: new Date().toISOString(), entry: e.id }];
}

/** The refusal of an entry of a closed day (#3737), undefined for an open one. */
export function closedDay({ log, kind, item, day: on }: Pick<StoredEntry, "log" | "kind" | "item" | "day">): Refused | undefined {
  const at = closedFor(projectOf(kind, item), log);
  if (!at || on > at.up_to) return undefined;
  const last = new Date(`${at.up_to}T12:00:00`).toLocaleDateString("en-US", { month: "long", day: "numeric", year: "numeric" });
  return { detail: `${logOf(log)?.label} is closed up to ${last} by ${at.by.name || at.by.email}. An entry of a closed day cannot be added, changed, deleted or restored until a Lead opens the days again` };
}

export function addEntry(n: NewEntry): StoredEntry | Refused {
  const log = recordable(n.kind, n.id).find((l) => l.key === n.log);
  if (!log) return isArchived(n.kind, n.id) ? { detail: "It is archived. Restore it first." } : { detail: "Nothing is recorded there" };
  const values = filled(log, {}, n.values);
  if (isRefused(values)) return values;
  const at = new Date().toISOString();
  const e: StoredEntry = { id: `ent_${next++}`, log: n.log, kind: n.kind, item: n.id, person: n.person || ME, day: n.day || day(0), note: n.note ?? "", values, by: ME, by_agent: false, version: 1, created_at: at, updated_at: at, changes: [] };
  const closed = closedDay(e);
  if (closed) return closed;
  entries = [...entries, e];
  noted(e, "log_entry_added");
  return e;
}

/** An entry with the same person, day, item and values. */
export const twin = (e: StoredEntry) => entries.filter((x) => x.id !== e.id && x.log === e.log && x.item === e.item && x.person === e.person && x.day === e.day && JSON.stringify(x.values) === JSON.stringify(e.values));

const saidOf = (e: StoredEntry): SaidValue[] => [
  ...valuesOf(e).map(({ label, text }) => ({ label, text })), { label: "Day", text: e.day }, { label: "Person", text: personOf(e.person).name || e.person }, ...(e.note ? [{ label: "Note", text: e.note }] : []),
];

export function changeEntry(e: StoredEntry, { values = {}, ...p }: EntryPatch): Refused | undefined {
  const to = filled(logOf(e.log)!, e.values, values);
  if (isRefused(to)) return to;
  const was = saidOf(e);
  const { kind = e.kind, id = e.item, person = e.person, day: on = e.day, note = e.note } = p;
  const closed = closedDay(e) ?? closedDay({ log: e.log, kind, item: id, day: on });
  if (closed) return closed;
  Object.assign(e, { kind, item: id, person, day: on, note, values: to, version: e.version + 1, updated_at: new Date().toISOString() });
  const now = saidOf(e);
  const differs = (a: SaidValue[], b: SaidValue[]) => a.filter((x) => !b.some((y) => y.label === x.label && y.text === x.text));
  e.changes = [...e.changes, { at: e.updated_at, by: personOf(ME), by_agent: false, was: differs(was, now), now: differs(now, was) }];
  noted(e, "log_entry_changed");
  return undefined;
}

/** Deletes an entry, and answers what puts it back. */
export function removeEntry(e: StoredEntry): () => void {
  entries = entries.filter((x) => x.id !== e.id);
  noted(e, "log_entry_removed");
  return () => { entries = [...entries, e]; };
}

/** The epics and items by name, for the rows and columns of a report. */
export const titleOf = (kind: "epic" | "work_item", id: string): string => {
  const x = kind === "epic" ? epics.find((e) => e.id === id) : items.find((i) => i.id === id);
  if (!x) return "";
  const project = store.get(x.project);
  return kind === "epic" ? `${x.title}, ${project?.summary.name ?? ""}` : `${project?.key ?? "PRJ"}-${x.number} ${x.title}`;
};
export const nameOfPerson = (email: string) => personOf(email).name || email;
