import type { LogReport, Missing, ReportCell } from "@/api/portal/hooks/logReport";
import type { WorkState } from "@/api/portal/hooks/work";
import { STATES } from "@/pages/projects/work/workWords";
import { sayMinutes } from "@/components/attributes/duration";
import { groups, groupViews } from "./attributeStore";
import { nameOfPerson, opens, within } from "./logStore";
import { store } from "./projectStore";
import { epics, items, itemView } from "./workStore";

// Reports over work items (#3739), as internal/project/worklog/logreport answers them.

type Item = (typeof items)[number];

interface Dimension {
  key: string;
  label: string;
  of: (x: Item) => string;
  say: (key: string) => string;
}

const MONTH = (key: string) => new Date(`${key}-15T12:00:00`).toLocaleDateString("en-US", { month: "long", year: "numeric" });
const valueOf = (kind: string, id: string, group: string, key: string) => groupViews(kind, id).find((g) => g.key === group)?.attributes.find((a) => a.key === key)?.values[0]?.text ?? "";
const mondayOf = (day: string) => { const d = new Date(`${day}T12:00:00Z`); d.setUTCDate(d.getUTCDate() - ((d.getUTCDay() + 6) % 7)); return d.toISOString().slice(0, 10); };
const WEEK = (key: string) => `Week of ${new Date(`${key}T12:00:00`).toLocaleDateString("en-US", { month: "long", day: "numeric", year: "numeric" })}`;
const closedOn = (x: Item) => (x.state === "closed" ? x.state_at.slice(0, 10) : "");
const NONE: Record<string, string> = { person: "Unassigned", closed_week: "Not closed", closed_month: "Not closed" };
const isTime = (key: string) => /_(week|month)$/.test(key);

const attributes = (): Dimension[] =>
  groups.flatMap((g) => (["work_item", "project"] as const).filter((k) => g.kinds.includes(k)).flatMap((kind) =>
    g.attributes.filter((a) => (a.type === "choice" || a.type === "yes_no") && a.visibility === "readers" && !a.retired && !a.multiple).map((a): Dimension => ({
      key: `${kind === "project" ? "project" : "attribute"}:${g.key}.${a.key}`, label: kind === "project" ? `${a.label} of the project` : a.label, of: (x) => valueOf(kind, kind === "project" ? x.project : x.id, g.key, a.key), say: (k) => k,
    }))));

const dimensions = (): Dimension[] => [
  { key: "person", label: "Assignee", of: (x) => x.assignee ?? "", say: nameOfPerson },
  { key: "project", label: "Project", of: (x) => x.project, say: (k) => store.get(k)?.summary.name ?? k },
  { key: "epic", label: "Epic", of: (x) => x.epic ?? "", say: (k) => epics.find((e) => e.id === k)?.title ?? k },
  { key: "state", label: "State", of: (x) => x.state, say: (k) => STATES.find((s) => s.id === (k as WorkState))?.title ?? k },
  { key: "created_week", label: "Week created", of: (x) => mondayOf(x.created_at.slice(0, 10)), say: WEEK },
  { key: "created_month", label: "Month created", of: (x) => x.created_at.slice(0, 7), say: MONTH },
  { key: "closed_week", label: "Week closed", of: (x) => closedOn(x) && mondayOf(closedOn(x)), say: WEEK },
  { key: "closed_month", label: "Month closed", of: (x) => closedOn(x).slice(0, 7), say: MONTH },
  ...attributes(),
];

/** The durations that add up: the estimate and the budget. */
const SUMS = [{ key: "estimate.time-estimate", label: "Total time estimate" }, { key: "work-budget.hours-budget", label: "Total hours budget" }];
const minutesOf = (text: string) => Number(/(\d+)h/.exec(text)?.[1] ?? 0) * 60 + Number(/(\d+)m/.exec(text)?.[1] ?? 0);

interface Asked { rows: Dimension; columns?: Dimension; show: string; held: Item[] }

/** The choice that names something there is not, when one does. */
function asked(q: URLSearchParams): Asked | Missing {
  const dims = dimensions();
  const project = q.get("project");
  if (project && (!store.has(project) || !opens(project))) return "project";
  const [rows, columns, show] = [dims.find((d) => d.key === (q.get("rows") ?? "person")), dims.find((d) => d.key === q.get("columns")), q.get("show") ?? "count"];
  if (show !== "count" && !SUMS.some((s) => s.key === show)) return "show";
  if (!rows) return "rows";
  if (q.get("columns") && !columns) return "columns";
  const states = q.get("states") ?? "open";
  const at = (x: Item) => (states === "closed" ? x.state_at : x.created_at).slice(0, 10);
  const held = items.filter((x) => !x.archived_at && opens(x.project) && (states === "any" || (x.state === "closed") === (states === "closed")) && (!project || within(project).includes(x.project)) && at(x) >= (q.get("from") ?? "0") && at(x) <= (q.get("to") ?? "9"));
  return { rows, columns, show, held };
}

export function workReport(q: URLSearchParams): LogReport | Missing {
  const a = asked(q);
  if (typeof a === "string") return a;
  const { rows, columns, show, held } = a;
  const label = (d: Dimension, k: string) => (k === "" ? NONE[d.key] ?? "None" : d.say(k));
  const cell = (all: Item[]): ReportCell => {
    if (show === "count") return { text: String(all.length), value: all.length, count: all.length };
    const [group, key] = show.split(".") as [string, string];
    const value = all.reduce((n, x) => n + minutesOf(valueOf("work_item", x.id, group, key)), 0);
    return { text: sayMinutes(value), value, count: all.length };
  };
  const order = STATES.map((s) => s.id as string);
  const inOrder = (d: Dimension) => (x: { key: string; label: string }, y: { key: string; label: string }) => (d.key === "state" ? order.indexOf(x.key) - order.indexOf(y.key) : isTime(d.key) ? x.key.localeCompare(y.key) : x.label.localeCompare(y.label));
  const keys = (d: Dimension) => [...new Set(held.map(d.of))].map((key) => ({ key, label: label(d, key) }));
  const found = columns ? keys(columns).sort(inOrder(columns)) : [];
  const cells = (all: Item[]) => Object.fromEntries(found.flatMap(({ key }) => { const at = all.filter((x) => columns!.of(x) === key); return at.length > 0 ? [[key, cell(at)]] : []; }));
  const lines = keys(rows).map((k) => { const all = held.filter((x) => rows.of(x) === k.key); return { ...k, cells: cells(all), total: cell(all) }; });
  lines.sort(rows.key === "state" || isTime(rows.key) ? inOrder(rows) : (x, y) => y.total.value - x.total.value);
  return {
    log: "work_items", show, rows: { key: rows.key, label: rows.label }, columns: columns ? { key: columns.key, label: columns.label } : null,
    choices: { shows: [{ key: "count", label: "Number of items" }, ...SUMS], dimensions: dimensions().map(({ key, label: l }) => ({ key, label: l })) },
    columns_found: found, lines, all: { cells: cells(held), total: cell(held) }, entries: held.length,
  };
}

export function reportItems(q: URLSearchParams) {
  const a = asked(q);
  if (typeof a === "string") return a;
  const [row, column] = [q.get("row"), q.get("column")];
  return a.held.filter((x) => (row === null || a.rows.of(x) === row) && (column === null || a.columns?.of(x) === column)).map((x) => itemView(x));
}
