import { delay, http, HttpResponse } from "msw";

import type { ToolAnswer, ToolRow } from "@/api/admin/hooks/tools";
import { mockNewestText, mockWriteText } from "../data/changes";
import { mockCallActivity } from "../data/dashboard";
import { mayUse, mockHidingRules, mockRunAs, mockToolPage, mockToolRows, mockToolTitle, TOOL_KINDS } from "../data/toolStore";
import { mockPersonaDetails } from "../data/personas";
import { mockList, type MockList } from "../serverList";
import { bulkAnswer, noDatabase, problem } from "./answers";

// The tools (#3441 to #3444, internal/admin/toolsapi).
// localStorage["mock-persona"] = "no-database" is a server that records no
// calls and whose configuration file says which tools are shown.

const TOOLS = "/api/v1/admin/tools";
const ME = "sarah.chen@example.com";
const NONE = "There is no tool with this name.";

const EFFECTS: Record<string, string> = { reads: "Only reads", adds: "Adds", changes: "Can change or delete", unstated: "Not stated" };
const STATES: Record<string, string> = { shown: "Shown", hidden: "Hidden", failing: "Fails often", changed: "Description changed" };
const personaName = (v: string) => mockPersonaDetails[v]?.display_name ?? v;
const kindAt = (t: ToolRow) => TOOL_KINDS.indexOf(t.kind);
const connOf = (t: ToolRow) => (t.connection_chosen ? "*" : t.connection || "-");
const byText = (of: (t: ToolRow) => string) => (a: ToolRow, b: ToolRow) => of(a).localeCompare(of(b)) || a.title.localeCompare(b.title);
const byNumber = (of: (t: ToolRow) => number) => (a: ToolRow, b: ToolRow) => of(a) - of(b) || a.title.localeCompare(b.title);

const LIST: MockList<ToolRow> = {
  text: (t) => [t.title, t.name, t.description, t.connection, t.kind_name],
  id: (t) => t.name,
  filters: {
    st: (t) => [t.hidden ? "hidden" : "shown", ...(t.fails_often ? ["failing"] : []), ...(t.changed ? ["changed"] : [])],
    effect: (t) => [t.effect],
    kind: (t) => [t.kind],
    conn: (t) => [connOf(t)],
    persona: (t) => { const may = mayUse(t.name); return may.length ? may : ["-"]; },
    use: (t) => [t.calls > 0 ? "called" : "not_called"],
  },
  order: byText((t) => t.title),
  sorts: {
    title: byText((t) => t.title), name: byText((t) => t.name), desc: byText((t) => t.description), effect: byText((t) => EFFECTS[t.effect]!), conn: byText(connOf),
    st: byNumber((t) => (t.hidden ? 0 : t.fails_often ? 1 : 2)), kind: byNumber(kindAt), calls: byNumber((t) => t.calls), failed: byNumber((t) => t.failed), people: byNumber((t) => t.personas),
  },
  labels: {
    st: (v) => STATES[v] ?? v, effect: (v) => EFFECTS[v] ?? v, kind: (v) => mockToolRows(false).find((t) => t.kind === v)?.kind_name ?? v,
    conn: (v) => ({ "*": "Chosen with each call", "-": "None" })[v] ?? v, persona: (v) => (v === "-" ? "No persona" : personaName(v)), use: (v) => (v === "called" ? "Called" : "Not called"),
  },
};

/** Why a tool could not be hidden or shown, or nothing after it was. */
function show(name: string, hidden: boolean): string | undefined {
  if (!mockToolTitle(name)) return NONE;
  const rules = mockHidingRules();
  if (hidden) mockWriteText("tools.deny", ME, JSON.stringify([...new Set([...rules, name])]));
  else {
    if (rules.includes(name)) mockWriteText("tools.deny", ME, JSON.stringify(rules.filter((r) => r !== name)));
    const left = mockToolPage(name, false)?.hidden;
    if (left) return `The rule ${left.rule} hides it.`;
  }
  return undefined;
}

const PNG = "iVBORw0KGgoAAAANSUhEUgAAAKAAAABaCAIAAACwpP4FAAAA1UlEQVR4nO3RQQ0AIBDAsAP/nuGNAvZoFSzZnpmBsM/vAHhqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBqsBquwDNZgCszXWjVkAAAAASUVORK5CYII=";
const STORES = ["Harbor Street", "Oak Avenue", "North Mall", "Station Square", "Lakeside"];
const rowsOf = (n: number) => Array.from({ length: n }, (_, i) => ({ store: `${STORES[i % 5]} ${i + 1}`, day: `2026-12-${String(1 + (i % 23)).padStart(2, "0")}`, sales: 1280.5 + i * 13, returned: i % 7 === 0 ? null : i % 4, open: i % 11 !== 0 }));
const COLUMNS = [{ name: "store", type: "varchar" }, { name: "day", type: "date" }, { name: "sales", type: "decimal" }, { name: "returned", type: "integer" }, { name: "open", type: "boolean" }];
const KNOWN = { key: "semantic_context", title: "About the table", value: { description: "Sales by store and day, after returns.", owners: ["Marcus Johnson"], tags: ["certified"], glossary_terms: ["Net sales"] } };

type Asked = { arguments: Record<string, unknown>; persona?: string };
const answer = (more: Partial<ToolAnswer>): ToolAnswer => ({ outcome: "worked", took_ms: 420, content: [], added: [], cut: false, ...more });

/** What the words of a query or a path make the mock answer, so that every state can be reached. */
function ofQuery(sql: string): ToolAnswer {
  if (/\bnowhere\b/i.test(sql)) return answer({ outcome: "failed", reason: "not_found", took_ms: 230, message: "line 1:15: Table 'hive.sales.nowhere' does not exist", hint: "Look for the table in the catalog, or with trino_browse." });
  if (/\bempty\b/i.test(sql)) return answer({ structured: { columns: COLUMNS, rows: [], row_count: 0 }, rows: 0, added: [KNOWN] });
  const many = !/limit\s+\d+/i.test(sql);
  const rows = rowsOf(many ? 1000 : Number(/limit\s+(\d+)/i.exec(sql)![1]));
  return answer({ took_ms: 1840, structured: { columns: COLUMNS, rows, row_count: rows.length }, rows: rows.length, cut: many, limit: 1000, added: [KNOWN, { key: "column_context", title: "What the columns mean", value: { sales: "In US dollars, before tax." } }] });
}

const ANSWERS: Record<string, (args: Record<string, unknown>) => ToolAnswer> = {
  trino_query: ({ sql }) => ofQuery(String(sql ?? "")),
  trino_execute: () => answer({ took_ms: 610, content: [{ type: "text", text: "3 rows were changed." }] }),
  s3_object: ({ key }) => (/\.png$/.test(String(key))
    ? answer({ content: [{ type: "image", data: PNG, mime: "image/png", name: String(key), size: 270 }] })
    : answer({ content: [{ type: "text", text: "Here is the file." }, { type: "file", data: "c3RvcmUsc2FsZXMKSGFyYm9yIFN0cmVldCwxMjgwLjUK", mime: "text/csv", name: "stores.csv", size: 33 }] })),
  notify: () => answer({ outcome: "held", took_ms: 60, approval_id: "apr-101", message: "This call needs an approval." }),
  run_script: () => answer({ outcome: "held", took_ms: 60, message: "This call needs an approval." }),
  search: ({ intent }) => answer({ took_ms: 380, structured: { results: [{ title: "Daily sales", kind: "Table", reference: "mcp:dataset:(trino,acme,iceberg.sales.daily_sales)" }, { title: "How revenue is counted", kind: "Knowledge page" }], intent }, content: [{ type: "text", text: "2 results" }] }),
  crm__add_note: () => answer({ content: [] }),
  platform_info: () => answer({ content: [{ type: "text", text: "ACME data platform\n\nCall search before any query." }, { type: "link", uri: "https://docs.example.com/platform", name: "How we work with data" }] }),
};

function refusal(name: string, { arguments: args, persona }: Asked) {
  if (!persona) return undefined;
  if (!mockPersonaDetails[persona]) return problem(400, "There is no persona with this name.");
  const limits = mockRunAs(name);
  if (limits.never || limits.refused.includes(String(args[limits.argument ?? ""]))) return problem(400, limits.why!);
  if (args.connection === "platform-admin") return problem(400, "The platform’s own connection cannot be used with the rights of a persona.");
  if (mayUse(name).includes(persona)) return undefined;
  return HttpResponse.json(answer({ outcome: "refused", reason: "persona", took_ms: 4, persona, message: `Persona “${personaName(persona)}” may not use ${name}.` }));
}

/** With whose rights the call was made, in the server's words. */
function rightsOf(name: string, persona?: string) {
  const whose = persona ? `The call had the rights of the persona “${personaName(persona)}”. What belongs to you, your sign-in at a connection among it, was still yours.` : "The call had your own access.";
  return /^(trino_|api_|s3_)|__/.test(name) ? `${whose} An automation it may have started runs with the rights of its owner.` : whose;
}

const listed = () => mockToolRows(noDatabase());

export const toolHandlers = [
  http.get(`${TOOLS}/list`, ({ request }) => mockList(request, listed(), LIST, { counted: !noDatabase(), read_only: noDatabase(), personas_total: Object.keys(mockPersonaDetails).length })),
  http.post(`${TOOLS}/bulk`, async ({ request }) => {
    if (noDatabase()) return problem(409, "Which tools are shown is set in the server’s configuration file.");
    const body = (await request.json()) as { action: "hide" | "show"; ids: string[] };
    return bulkAnswer(body, (name) => show(name, body.action === "hide"));
  }),
  http.get(`${TOOLS}/hidden`, () => {
    const fromFile = noDatabase();
    const all = mockToolRows(fromFile);
    const kept = mockNewestText("tools.deny");
    const rules = fromFile ? [] : mockHidingRules().map((rule) => ({ rule, is_name: !rule.includes("*"), tools: all.filter((t) => (t.hidden?.rule ?? t.name) === rule && t.hidden).map(({ name, title }) => ({ name, title })) }));
    return HttpResponse.json({ rules, only: fromFile ? ["search", "fetch", "trino_*", "calendar__*"] : [], read_only: fromFile, version: String(kept?.id ?? 0), changed_by: kept?.by, changed_at: kept?.at });
  }),
  http.get(`${TOOLS}/:name/page`, ({ params }) => {
    const page = mockToolPage(String(params.name), noDatabase());
    return page ? HttpResponse.json(page) : problem(404, NONE);
  }),
  http.get(`${TOOLS}/:name/activity`, ({ params, request }) => {
    if (noDatabase()) return problem(404, "Calls are not recorded on this server.");
    const { tools: _tools, other: _other, ...activity } = mockCallActivity(new URL(request.url).searchParams.get("at") ?? "24h", String(params.name));
    return HttpResponse.json(activity);
  }),
  http.post(`${TOOLS}/:name/try`, async ({ params, request }) => {
    const name = String(params.name);
    const asked = (await request.json()) as Asked;
    const page = mockToolPage(name, false);
    if (!page) return problem(404, NONE);
    const no = refusal(name, asked);
    if (no) return no;
    if (/\bslow\b/i.test(JSON.stringify(asked.arguments))) await delay(60_000);
    if (/\bcrash\b/i.test(JSON.stringify(asked.arguments))) return HttpResponse.error();
    const given = ANSWERS[name]?.(asked.arguments) ?? answer({ content: [{ type: "text", text: JSON.stringify({ status: "done", items: [{ id: "it-1", name: "First" }, { id: "it-2", name: "Second" }] }) }] });
    return HttpResponse.json({ ...given, persona: asked.persona, rights: rightsOf(name, asked.persona) });
  }),
  // The connections with rules of their own answer before this one.
  http.get("/api/v1/admin/gateway/connections/:name/enrichment-rules", () => HttpResponse.json([])),
];
