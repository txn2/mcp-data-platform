import type { Param } from "@/api/automations/one";
import type { ChangedPart, OneVersion, SavedVersion } from "@/api/automations/versions";
import { asksOf } from "./asks";
import { sourceOf } from "./code";
import { ago, mayChange, ME, SAM, type MockAutomation } from "./store";

// Every version of the mock automations. Those before the page was opened are
// made up from the code as it is, backwards.

interface Kept {
  version: number;
  saved_at: string;
  saved_by: string;
  source: string;
  params: Param[];
  changed: ChangedPart[];
  change_summary?: string;
  by_assistant?: boolean;
  by_automation?: SavedVersion["by_automation"];
  saved_together?: SavedVersion["saved_together"];
  never_used?: boolean;
}

interface Past extends Omit<Partial<Kept>, "source" | "params"> {
  /** The code before this version. */
  before?: (source: string) => string;
  /** The questions before this version. */
  asked?: (params: Param[]) => Param[];
}

/** What changed in each version of the report, the newest first. */
const REPORT: Past[] = [
  { change_summary: "Stores that are closed on Mondays are no longer shown with 0.", before: (s) => s.replace('    if not rows:\n        fail("there are no sales for this week yet")\n\n', ""), changed: ["code"] },
  { changed: ["description", "tags"] },
  { change_summary: "Returns can be taken off the sales.", before: (s) => s.replace(/def net\(sales, returns\):[\s\S]*?return sales\n\n\n/, "").replace('net(r["sales"], r["returns"])', 'r["sales"]').replace(/def test_net\(\):[\s\S]*?80\)\n\n\n/, "").replace("sales, returns FROM", "sales FROM"), asked: (p) => p.filter((x) => x.name !== "returns"), changed: ["code", "form"], by_assistant: true },
  { change_summary: "It says how far it is while it runs.", before: (s) => s.replace('    platform.progress(len(out), len(rows), "Stores")\n', ""), changed: ["code"], saved_by: SAM, never_used: true },
  { change_summary: "It uses version 2 of Date Windows.", before: (s) => s.replace("date-windows@2", "date-windows@1"), changed: ["code"], saved_together: { scripts: [{ id: "script-005", name: "nightly-orders-load", version: 3 }], others: 1 } },
  { change_summary: "The report can be made for one region only.", before: (s) => s.replace(/def pick\(rows, region\):[\s\S]*?== region\]\n\n\n/, "").replace('pick(rows, run.params["region"])', "rows"), asked: (p) => p.filter((x) => x.name !== "region"), changed: ["code", "form"], saved_by: SAM },
  { changed: ["name"], by_automation: { id: "script-007", name: "sync-templates", display_name: "Sync Query Templates" } },
  { change_summary: "The store support team is told when it is ready.", before: (s) => s.replace('    platform.notify(channel="store-support", title="Weekly sales are ready")\n', ""), changed: ["code"] },
];

const LIBRARY: Past[] = [
  { change_summary: "New Year is a holiday too.", before: (s) => s.replace('["12-25", "01-01"]', '["12-25"]'), changed: ["code"] },
  { change_summary: "It knows holidays.", before: (s) => s.replace(/HOLIDAYS = .*\n\n\n/, "").replace(/def is_holiday\(day\):[\s\S]*$/, ""), changed: ["code"] },
  { change_summary: "It knows months.", before: (s) => s.replace(/def month_of\(day\):[\s\S]*?\}\n\n\n/, ""), changed: ["code"] },
];

const PARTS: ChangedPart[][] = [["code"], ["code", "form"], ["description"], ["code"], ["category", "tags"]];
const SAID = ["Region 260 was added.", undefined, undefined, "It reads the newest rows first.", undefined];

/** An automation that nobody wrote a history for: one line of its code grows with each version. */
const usual = (n: number): Past => ({
  changed: PARTS[n % 5],
  change_summary: SAID[n % 5],
  before: PARTS[n % 5]!.includes("code") ? (s) => (/ LIMIT \d+/.test(s) ? s.replace(/ LIMIT (\d+)/, (_, m: string) => ` LIMIT ${Number(m) - 100}`) : s.replace(/("SELECT \* FROM \w+)/, "$1 LIMIT 90000")) : undefined,
});

const histories = new Map<string, Kept[]>();
/** No version has been saved since the start. */
export const forgetVersions = () => histories.clear();

export function historyOf(a: MockAutomation): Kept[] {
  const kept = histories.get(a.id);
  if (kept) return kept;
  const past = a.id === "script-001" ? REPORT : a.library ? LIBRARY : [];
  let [source, params] = [sourceOf(a), asksOf(a.id)];
  const started = (Date.now() - Date.parse(a.updated_at)) / 60_000;
  const made: Kept[] = [];
  for (let version = a.version; version > 0; version--) {
    const { before, asked, ...said } = past[a.version - version] ?? usual(version);
    made.push({ version, saved_at: ago(started + (a.version - version) * 8700), saved_by: a.owner || ME, source, params, changed: [], ...(version > 1 && said) });
    source = before?.(source) ?? source;
    params = asked?.(params) ?? params;
  }
  histories.set(a.id, made);
  return made;
}

/** A save makes a version. */
export function record(a: MockAutomation, changed: ChangedPart[], more: Partial<Kept> = {}): void {
  const [last, ...rest] = historyOf(a);
  const version = a.version + 1;
  const now = new Date().toISOString();
  Object.assign(a, { version, updated_at: now });
  histories.set(a.id, [{ version, saved_at: now, saved_by: ME, source: last!.source, params: last!.params, changed, ...more }, last!, ...rest]);
}

/** Lines that only one of the two has. */
function lines(from: string, to: string): { lines_added: number; lines_removed: number } {
  const left = new Map<string, number>();
  from.split("\n").forEach((l) => left.set(l, (left.get(l) ?? 0) + 1));
  let added = 0;
  for (const l of to.split("\n")) {
    const n = left.get(l) ?? 0;
    if (n > 0) left.set(l, n - 1);
    else added++;
  }
  return { lines_added: added, lines_removed: [...left.values()].reduce((sum, n) => sum + n, 0) };
}

const labelOf = (p: Param) => p.label || p.name;

function formOf(from: Param[], to: Param[]): SavedVersion["form"] {
  const was = new Map(from.map((p) => [p.name, p]));
  const is = new Set(to.map((p) => p.name));
  return {
    new: to.filter((p) => !was.has(p.name)).map(labelOf),
    changed: to.filter((p) => was.has(p.name) && JSON.stringify(was.get(p.name)) !== JSON.stringify(p)).map(labelOf),
    gone: from.filter((p) => !is.has(p.name)).map(labelOf),
  };
}

function compared(v: Kept, other: Kept | undefined) {
  if (!other) return { ...lines("", v.source), form: {} };
  return { ...lines(other.source, v.source), form: formOf(other.params, v.params) };
}

const said = ({ version, saved_at, saved_by, change_summary }: Kept) => ({ version, saved_at, saved_by, change_summary });

/** An automation of an application runs its newest version where it is tried, and the one before it for everybody. */
const IN_APPLICATION = ["au-late", "au-refunds"];
const runsWhere = (a: MockAutomation, i: number, all: number): Pick<SavedVersion, "runs_now" | "environments"> => {
  if (!IN_APPLICATION.includes(a.id)) return { runs_now: i === 0 };
  const live = Math.min(1, all - 1);
  const environments = [...(i === 0 ? ["development"] : []), ...(i === live ? ["production"] : [])];
  return { runs_now: i === live, ...(environments.length > 0 && { environments }) };
};

export function rowsOf(a: MockAutomation): SavedVersion[] {
  const all = historyOf(a);
  return all.map((v, i) => {
    const { source: _source, params: _params, ...rest } = v;
    return { ...rest, ...compared(v, all[i + 1]), previous: all[i + 1]?.version ?? 0, ...runsWhere(a, i, all.length), ...(!a.library && mayChange(a.owner) && { roles: ["analyst", "sales"] }) };
  });
}

const functionsOf = (source: string) => new Map([...source.matchAll(/^def (\w+)\([\s\S]*?(?=^\S|$(?![\s\S]))/gm)].map((m) => [m[1]!, m[0]]));

function functions(from: string, to: string): NonNullable<OneVersion["functions"]> {
  const [was, is] = [functionsOf(from), functionsOf(to)];
  const names = [...new Set([...is.keys(), ...was.keys()])].filter((n) => !n.startsWith("test_") && was.get(n) !== is.get(n));
  return names.map((name) => ({ name, change: !was.has(name) ? "new" : is.has(name) ? "changed" : "gone" }));
}

export function versionOf(a: MockAutomation, version: number, against?: number): OneVersion | undefined {
  const all = historyOf(a);
  const at = all.findIndex((v) => v.version === version);
  const v = all[at];
  if (!v) return undefined;
  const other = against === undefined ? all[at + 1] : all.find((x) => x.version === against);
  const between = other ? all.filter((x) => x.version <= version && x.version > other.version) : [];
  return {
    ...rowsOf(a)[at]!,
    ...compared(v, other),
    changed: other ? [...new Set(between.flatMap((x) => x.changed))] : [],
    source: v.source,
    params: v.params,
    next: all[at - 1]?.version ?? 0,
    with: other && { version: other.version, saved_at: other.saved_at, source: other.source },
    between: between.length > 1 ? between.map(said) : [],
    functions: a.library && other ? functions(other.source, v.source) : undefined,
  };
}
