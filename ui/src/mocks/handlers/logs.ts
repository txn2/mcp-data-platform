import { http, HttpResponse } from "msw";

import type { LogInput, LogsSettings } from "@/api/admin/hooks/logs";
import type { AttributeDefinition } from "@/api/portal/hooks/attributes";
import type { LogReport, Missing, ReportCell, ReportClosed } from "@/api/portal/hooks/logReport";
import { LOG_TARGETS, type EntryPatch, type EntryValue, type Log, type LogEntry, type LogTarget, type NewEntry } from "@/api/portal/hooks/logs";
import { groups, groupViews } from "../data/attributeStore";
import {
  addEntry, budgetOf, changeEntry, closeDays, closedDay, closedDays, closedFor, entries, entriesUnder, entryView, forOthers, isRefused, isShelved, leads, loggedOf, loggedOn, logOf, logs, logsRead, nameOfPerson, newestFirst, opens, projectLogs, projectOf, readable, recordable, removeEntry, sayValue,
  SUMS, sumOf, titleOf, turnLog, twin, within, type StoredEntry,
} from "../data/logStore";
import { ME, store } from "../data/projectStore";
import { findEpic, findItem } from "../data/workStore";
import { reportItems, workReport } from "../data/workReport";
import { noProject, problem } from "./projectLists";
import { mockUndo } from "./shared";

// Logs, their entries and reports over them (#3712 to #3714), as
// internal/project/worklog answers them.

const PORTAL = "/api/v1/portal";
const ADMIN = "/api/v1/admin/logs";
const ENTRIES = `${PORTAL}/log-entries`;
const CLOSED = `${PORTAL}/projects/:id/logs/:log/closed`;

const notLead = () => problem(403, "Only a Lead closes the days of a logbook and opens them again");
/** What closing a logbook on a project up to a day covers. */
const upToDay = (id: string, log: string, day: string) => entries.filter((e) => e.log === log && e.day <= day && within(id).includes(projectOf(e.kind, e.item)));

const queryOf = (request: Request) => new URL(request.url).searchParams;
const missing = () => problem(404, "no such entry");
const slugOf = (label: string) => label.trim().toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");
const isTarget = (kind: string | null): kind is LogTarget => LOG_TARGETS.some((t) => t === kind);
const there = (kind: LogTarget, id: string) => (kind === "project" ? store.has(id) : Boolean(kind === "epic" ? findEpic(undefined, id) : findItem(undefined, id))) && opens(projectOf(kind, id));
const between = (q: URLSearchParams) => (e: StoredEntry) => e.day >= (q.get("from") || "0") && e.day <= (q.get("to") || "9");
const paged = (rows: StoredEntry[], q: URLSearchParams, most = 50) => rows.slice(Number(q.get("offset") ?? 0), Number(q.get("offset") ?? 0) + Number(q.get("limit") ?? most)).map(entryView);

/* Reports. */

const MONTH = (key: string) => new Date(`${key}-15T12:00:00`).toLocaleDateString("en-US", { month: "long", year: "numeric" });
const itemOf = (e: StoredEntry) => (e.kind === "work_item" ? e.item : "");
const epicOf = (e: StoredEntry) => (e.kind === "epic" ? e.item : (findItem(undefined, itemOf(e))?.epic ?? ""));

interface Dimension {
  key: string;
  label: string;
  of: (e: StoredEntry) => string;
  say: (key: string) => string;
}

/** The attributes of what an entry is on: the item's own, else its epic's, else its project's. */
function attributeDimensions(): Dimension[] {
  const near = (e: StoredEntry): [LogTarget, string][] => [[e.kind, e.item], ["epic", epicOf(e)], ["project", projectOf(e.kind, e.item)]];
  return groups.filter((g) => g.kinds.some(isTarget)).flatMap((g) => g.attributes.filter((a) => ["choice", "yes_no", "text", "person"].includes(a.type) && !a.multiple && !a.retired && a.visibility === "readers").map((a): Dimension => {
    const held = (kind: LogTarget, id: string) => (id ? groupViews(kind, id).find((v) => v.key === g.key)?.attributes.find((v) => v.key === a.key)?.values[0]?.text : undefined);
    return { key: `attribute:${g.key}.${a.key}`, label: a.label, of: (e) => near(e).map(([kind, id]) => held(kind, id)).find(Boolean) ?? "", say: (k) => k };
  }));
}

function dimensionsOf(log: Log): Dimension[] {
  const own = log.fields.filter((f) => (f.type === "choice" || f.type === "yes_no") && !f.retired).map((f): Dimension => ({
    key: `field:${f.key}`, label: f.label, of: (e) => (e.values[f.key] === undefined ? "" : String(e.values[f.key])), say: (k) => sayValue(f, f.type === "yes_no" ? k === "true" : k),
  }));
  return [
    { key: "person", label: "Person", of: (e) => e.person, say: nameOfPerson },
    { key: "project", label: "Project", of: (e) => projectOf(e.kind, e.item), say: (k) => store.get(k)?.summary.name ?? k },
    { key: "epic", label: "Epic", of: epicOf, say: (k) => titleOf("epic", k) },
    { key: "work_item", label: "Work item", of: itemOf, say: (k) => titleOf("work_item", k) },
    { key: "month", label: "Month", of: (e) => e.day.slice(0, 7), say: MONTH },
    ...own,
    ...attributeDimensions(),
  ];
}

/** The fields that add up. One for Leads only is left out where the reader is none in a project of the report. */
const summed = (log: Log, project: string | null) => log.fields.filter((f) => SUMS.includes(f.type) && !f.retired && (f.visibility === "readers" || (project ? within(project) : [...store.keys()].filter(opens)).every(leads)));

interface Asked {
  log: Log;
  show?: AttributeDefinition;
  sums: AttributeDefinition[];
  rows: Dimension;
  columns?: Dimension;
  currency: string;
  currencies: string[];
  held: StoredEntry[];
}

/** The words for a choice that names something there is not. */
const NOT_THERE = (what: Missing, of: string) => {
  if (what === "log") return "there is no log by that name";
  return what === "project" ? "no project by that id that you are on the team of" : `${of} no field by that name to show or to group by`;
};
const lacks = (what: Missing, of = "Work items have") => problem(404, NOT_THERE(what, of), { missing: what });

function asked(q: URLSearchParams): Asked | ReturnType<typeof problem> {
  const log = logsRead().find((l) => l.key === q.get("log"));
  if (!log) return lacks("log");
  const project = q.get("project");
  if (project && (!store.has(project) || !opens(project))) return lacks("project");
  const dims = dimensionsOf(log);
  const [rows, columns] = [dims.find((d) => d.key === (q.get("rows") ?? "person")), q.get("columns") ? dims.find((d) => d.key === q.get("columns")) : undefined];
  const sums = summed(log, project);
  const want = q.get("show") ?? sums[0]?.key ?? "count";
  const show = sums.find((f) => f.key === want);
  const has = `${log.label} has`;
  if (want !== "count" && !show) return lacks("show", has);
  if (!rows) return lacks("rows", has);
  if (q.get("columns") && !columns) return lacks("columns", has);
  const all = entries.filter((e) => e.log === log.key && opens(projectOf(e.kind, e.item)) && between(q)(e) && (!project || within(project).includes(projectOf(e.kind, e.item))));
  const currencies = show?.type === "money" ? sumOf(show, all).map((a) => a.currency!) : [];
  const currency = q.get("currency") ?? (currencies.length === 1 ? currencies[0]! : "");
  // An entry in another currency than the one that is shown is not counted.
  const held = show && currency ? all.filter((e) => { const v = e.values[show.key]; return typeof v !== "object" || v.currency === currency; }) : all;
  return { log, show, sums, rows, columns, currency, currencies, held };
}

const NONE = "None";

function cellOf({ show, currency }: Asked, rows: StoredEntry[]): ReportCell {
  if (!show) return { text: String(rows.length), value: rows.length, count: rows.length };
  const sum = sumOf(show, rows).find((a) => (a.currency ?? "") === currency);
  return { text: sum?.text ?? sayValue(show, currency ? { amount: 0, currency } : 0), value: sum?.value ?? 0, count: rows.length };
}

function reportOf(a: Asked): LogReport {
  const { log, show, rows, columns, held } = a;
  const label = (d: Dimension, k: string) => (k === "" ? NONE : d.say(k));
  const keys = (d: Dimension) => [...new Set(held.map(d.of))];
  const found = columns ? keys(columns).map((key) => ({ key, label: label(columns, key) })).sort((x, y) => x.label.localeCompare(y.label)) : [];
  const cells = (all: StoredEntry[]) => Object.fromEntries(found.flatMap(({ key }) => { const at = all.filter((e) => columns!.of(e) === key); return at.length > 0 ? [[key, cellOf(a, at)]] : []; }));
  const lines = keys(rows).map((key) => { const all = held.filter((e) => rows.of(e) === key); return { key, label: label(rows, key), cells: cells(all), total: cellOf(a, all) }; });
  lines.sort((x, y) => (rows.key === "month" ? x.key.localeCompare(y.key) : y.total.value - x.total.value));
  return {
    log: log.key, show: show?.key ?? "count", ...(a.currency && { currency: a.currency }), rows: { key: rows.key, label: rows.label }, columns: columns ? { key: columns.key, label: columns.label } : null,
    choices: {
      shows: [...a.sums.map((f) => ({ key: f.key, label: `Total ${f.label.toLowerCase()}` })), { key: "count", label: "Number of entries" }],
      dimensions: dimensionsOf(log).map(({ key, label: l }) => ({ key, label: l })), ...(a.currencies.length > 0 && { currencies: a.currencies }),
    },
    columns_found: found, lines, all: { cells: cells(held), total: cellOf(a, held) }, entries: held.length,
  };
}

/** How much of the days asked for is closed, over the projects there are entries in (#3737). */
function closedOf({ log, held }: Asked, from: string, to: string): ReportClosed {
  const days = [...new Set(held.map((e) => projectOf(e.kind, e.item)))].map((p) => closedFor(p, log.key)?.up_to ?? "").sort();
  if (!days.some((d) => d !== "" && d >= from)) return { period: "none" };
  const least = days[0]!;
  if (to !== "" && least >= to) return { period: "whole", up_to: least };
  return { period: "part", ...(least !== "" && least >= from && { up_to: least }) };
}

const severalCurrencies = (a: Asked) => problem(400, "The amounts are in several currencies. Choose one.", { currencies: a.currencies, field: "currency" });

/** What the second column of a type holds. */
const TWO: Partial<Record<AttributeDefinition["type"], string>> = { duration: "minutes", money: "currency" };
const quoted = (v: string) => (/[",\n]/.test(v) ? `"${v.replace(/"/g, '""')}"` : v);

/* The logs themselves. */

const ALIKE = (text: string) => text.toLowerCase().replace(/[^a-z0-9]/g, "").replace(/s$/, "");

const adminLog = (l: Log): Log => ({ ...l, entries: entries.filter((e) => e.log === l.key).length, fields: l.fields.map((f) => ({ ...f, uses: entries.filter((e) => e.log === l.key && e.values[f.key] !== undefined).length })) });

function connectable(): LogsSettings["connectable"] {
  return groups.filter((g) => g.kinds.some(isTarget)).flatMap((g) => g.attributes.filter((a) => SUMS.includes(a.type) && !a.retired).map((a) => ({ attribute: `${g.key}.${a.key}`, label: a.label, group: g.label, type: a.type })));
}

/** The fields as they are kept: one that is left out is retired where an entry holds it, and gone otherwise. */
function fieldsOf(sent: LogInput["fields"], now?: Log): AttributeDefinition[] {
  const next = sent.map(({ merge: _merge, key, options, ...f }): AttributeDefinition => {
    const named = key ?? slugOf(f.label);
    return { ...f, key: named, id: `atr_log_${named}`, options: options.map((o) => ({ ...o, key: o.key ?? slugOf(o.label) })) };
  });
  const gone = (now?.fields ?? []).filter((f) => !next.some((n) => n.key === f.key) && entries.some((e) => e.log === now!.key && e.values[f.key] !== undefined));
  return [...next, ...gone.map((f) => ({ ...f, retired: true }))];
}

async function saveLog(request: Request, now?: Log) {
  const { log: sent, new: accepted } = (await request.json()) as { log: LogInput; new?: boolean };
  const alike = logs.filter((l) => l !== now && ALIKE(l.label) === ALIKE(sent.label));
  if (alike.length > 0 && !accepted) return problem(409, "The name looks like one in use", { names: alike.map((l) => ({ group: l.label, uses: 0 })) });
  if (sent.fields.length === 0) return problem(400, "A logbook needs at least one field");
  const next: Log = { ...sent, key: now?.key ?? slugOf(sent.label), position: now?.position ?? logs.length, fields: fieldsOf(sent.fields, now) };
  if (now) Object.assign(now, next);
  else logs.push(next);
  return HttpResponse.json(adminLog(now ?? next), { status: now ? 200 : 201 });
}

export const logHandlers = [
  http.get(ADMIN, () => HttpResponse.json({ logs: logs.map(adminLog), connectable: connectable() })),
  http.post(ADMIN, ({ request }) => saveLog(request)),
  http.put(`${ADMIN}/:log`, ({ params, request }) => { const now = logOf(String(params.log)); return now ? saveLog(request, now) : problem(404, "no such logbook"); }),
  http.delete(`${ADMIN}/:log`, ({ params }) => {
    const now = logOf(String(params.log));
    if (!now) return problem(404, "no such logbook");
    const held = entries.filter((e) => e.log === now.key).length;
    if (held > 0) return problem(409, `${now.label} has ${held} ${held === 1 ? "entry" : "entries"}. Delete them first.`);
    logs.splice(logs.indexOf(now), 1);
    return HttpResponse.json({ status: "deleted" });
  }),

  http.get(`${PORTAL}/logs`, () => HttpResponse.json({ logs: logsRead() })),
  http.get(`${PORTAL}/projects/:id/logs`, ({ params }) => (store.has(String(params.id)) ? HttpResponse.json({ logs: projectLogs(String(params.id)) }) : noProject())),
  http.put(`${PORTAL}/projects/:id/logs/:log`, async ({ params, request }) => {
    const id = String(params.id);
    if (!store.has(id)) return noProject();
    if (!leads(id)) return problem(403, "Only a Lead changes this");
    turnLog(id, String(params.log), ((await request.json()) as { on: boolean }).on);
    return HttpResponse.json({ logs: projectLogs(id) });
  }),

  http.get(CLOSED, ({ params, request }) => {
    const [id, log] = [String(params.id), String(params.log)];
    if (!store.has(id)) return noProject();
    if (!leads(id)) return notLead();
    const held = upToDay(id, log, queryOf(request).get("up_to") ?? "");
    return HttpResponse.json({ entries: held.length, totals: loggedOf(held).flatMap((l) => l.totals), more: false });
  }),
  http.put(CLOSED, async ({ params, request }) => {
    const [id, log] = [String(params.id), String(params.log)];
    if (!leads(id)) return notLead();
    const { up_to, expected } = (await request.json()) as { up_to: string; expected: number };
    const held = upToDay(id, log, up_to).length;
    if (held !== expected) return problem(409, `there are ${held} entries up to that day now, so nothing was closed. Look at the total again, then close the days`, { entries: held });
    closeDays(id, log, up_to);
    return HttpResponse.json({ logs: projectLogs(id) });
  }),
  http.delete(CLOSED, ({ params }) => {
    if (!leads(String(params.id))) return notLead();
    closedDays.delete(`${String(params.id)}:${String(params.log)}`);
    return HttpResponse.json({ logs: projectLogs(String(params.id)) });
  }),

  http.get(`${PORTAL}/logged`, ({ request }) => {
    const q = queryOf(request);
    const [kind, id] = [q.get("kind"), q.get("id") ?? ""];
    if (!isTarget(kind) || !there(kind, id)) return problem(404, "no such item");
    const own = budgetOf(kind, id);
    const above = kind === "work_item" && !own ? budgetOf("epic", findItem(undefined, id)?.epic ?? "") : undefined;
    return HttpResponse.json({ logs: loggedOn(kind, id), recordable: recordable(kind, id).map((l) => l.key), for_others: forOthers(kind, id).map((l) => l.key), fields: Object.fromEntries(recordable(kind, id).map((l) => [l.key, readable(l, projectOf(kind, id)).filter((f) => !f.retired).map((f) => f.key)])), ...(above && { above }), closed: Object.fromEntries(logs.flatMap((l) => { const c = closedFor(projectOf(kind, id), l.key); return c ? [[l.key, c]] : []; })), archived: isShelved(kind, id) });
  }),
  http.get(ENTRIES, ({ request }) => {
    const q = queryOf(request);
    const [kind, id] = [q.get("kind"), q.get("id") ?? ""];
    if (isTarget(kind) && !there(kind, id)) return problem(404, "no such item");
    const near = isTarget(kind) ? entriesUnder(kind, id).filter((e) => q.get("under") === "true" || e.item === id) : entries.filter((e) => opens(projectOf(e.kind, e.item)));
    const rows = near.filter((e) => (!q.get("log") || e.log === q.get("log")) && (!q.get("person") || e.person === q.get("person")) && between(q)(e)).sort(newestFirst);
    return HttpResponse.json({ entries: paged(rows, q), total: rows.length, totals: loggedOf(rows) });
  }),
  http.post(ENTRIES, async ({ request }) => {
    const { entries: sent, again } = (await request.json()) as { entries: NewEntry[]; again?: boolean };
    const made: StoredEntry[] = [];
    for (const [entry, n] of sent.entries()) {
      const e = addEntry(n);
      if (isRefused(e)) {
        made.forEach(removeEntry);
        return problem(400, e.detail, { entry, ...(e.field && { field: e.field }) });
      }
      made.push(e);
    }
    const existing = again ? [] : made.flatMap(twin);
    if (existing.length === 0) return HttpResponse.json({ entries: made.map(entryView), existing: [] }, { status: 201 });
    made.forEach(removeEntry);
    return HttpResponse.json({ entries: [], existing: existing.map(entryView) });
  }),
  http.patch(`${ENTRIES}/:id`, async ({ params, request }) => {
    const e = entries.find((x) => x.id === params.id);
    if (!e || !opens(projectOf(e.kind, e.item))) return missing();
    const shut = closedDay(e);
    if (shut) return problem(400, shut.detail);
    if (!entryView(e).can_change) return problem(403, "You can change only your own entries");
    const patch = (await request.json()) as EntryPatch;
    if (patch.base_version !== e.version) return problem(409, "The entry was changed since you opened it", { type: "urn:mcp-data-platform:problem:changed-since", changed_by: e.by, changed_at: e.updated_at });
    const no = changeEntry(e, patch);
    return no ? problem(400, no.detail, { ...(no.field && { field: no.field }) }) : HttpResponse.json(entryView(e));
  }),
  http.delete(`${ENTRIES}/:id`, ({ params }) => {
    const e = entries.find((x) => x.id === params.id);
    if (!e || !opens(projectOf(e.kind, e.item))) return missing();
    const shut = closedDay(e);
    if (shut) return problem(400, shut.detail);
    if (!entryView(e).can_change) return problem(403, "You can delete only your own entries");
    return HttpResponse.json({ undo: mockUndo(removeEntry(e)) });
  }),
  http.get(`${ENTRIES}/:id/history`, ({ params }) => { const e = entries.find((x) => x.id === params.id); return e ? HttpResponse.json({ changes: e.changes }) : missing(); }),

  http.get(`${PORTAL}/my-entries`, ({ request }) => {
    const rows = entries.filter((e) => e.person === ME && opens(projectOf(e.kind, e.item)) && between(queryOf(request))(e)).sort(newestFirst);
    const days = [...new Set(rows.map((e) => e.day))].map((day) => { const all = rows.filter((e) => e.day === day); return { day, totals: loggedOf(all).flatMap((l) => l.totals), entries: all.map(entryView) }; });
    return HttpResponse.json({ days, totals: loggedOf(rows) });
  }),

  http.get(`${PORTAL}/log-report`, ({ request }) => {
    if (queryOf(request).get("log") === "work_items") {
      const report = workReport(queryOf(request));
      return typeof report === "string" ? lacks(report) : HttpResponse.json(report);
    }
    const a = asked(queryOf(request));
    if (a instanceof Response) return a;
    if (a.currencies.length > 1 && !a.currency) return severalCurrencies(a);
    return HttpResponse.json({ ...reportOf(a), closed: closedOf(a, queryOf(request).get("from") ?? "", queryOf(request).get("to") ?? "") });
  }),
  http.get(`${PORTAL}/log-report/entries`, ({ request }) => {
    const q = queryOf(request);
    if (q.get("log") === "work_items") { const all = reportItems(q); return typeof all === "string" ? lacks(all) : HttpResponse.json({ items: all.slice(0, Number(q.get("limit") ?? 50)), total: all.length }); }
    const a = asked(q);
    if (a instanceof Response) return a;
    const [row, column] = [q.get("row"), q.get("column")];
    const rows = a.held.filter((e) => (row === null || a.rows.of(e) === row) && (column === null || a.columns?.of(e) === column)).sort(newestFirst);
    return HttpResponse.json({ entries: paged(rows, q), total: rows.length });
  }),
  http.get(`${PORTAL}/log-report.csv`, ({ request }) => {
    const q = queryOf(request);
    // Without a figure to show it holds every entry, whatever the currency.
    if (!q.get("show")) q.set("show", "count");
    const a = asked(q);
    if (a instanceof Response) return a;
    if (a.currencies.length > 1 && !a.currency) return severalCurrencies(a);
    const { fields } = a.log;
    const heads = (f: AttributeDefinition) => (TWO[f.type] ? [f.label, `${f.label} (${TWO[f.type]})`] : [f.unit ? `${f.label} (${f.unit})` : f.label]);
    const cells = (f: AttributeDefinition, v?: EntryValue) => {
      if (!v) return heads(f).map(() => "");
      if (typeof v.value === "object" && v.value) return [Number(v.value.amount).toFixed(2), v.value.currency];
      return f.type === "duration" || f.unit ? [...(f.type === "duration" ? [v.text] : []), String(v.value)] : [v.text];
    };
    const line = (e: LogEntry) => [e.day, e.person.name || e.person.email, e.on.project.name, e.on.reference ?? "", e.on.title, ...fields.flatMap((f) => cells(f, e.values.find((v) => v.field === f.key))), e.note];
    const rows = [...a.held].sort(newestFirst).reverse().map(entryView);
    const text = [["Day", "Person", "Project", "Number", "Title", ...fields.flatMap(heads), "Note"], ...rows.map(line)].map((l) => l.map(quoted).join(",")).join("\r\n");
    return new HttpResponse(text, { headers: { "Content-Type": "text/csv; charset=utf-8", "Content-Disposition": `attachment; filename="${a.log.key}.csv"` } });
  }),
];
