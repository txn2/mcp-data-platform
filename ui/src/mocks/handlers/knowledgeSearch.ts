import { http, HttpResponse } from "msw";

import type { Found, FoundKind, KindFound } from "@/api/portal/hooks/knowledgeSearch";
import { mockAssets } from "../data/assets";
import { holding } from "../data/attributeStore";
import { allDefinitions, tableRows } from "../data/catalog";
import { ME, mockInsights } from "../data/insights";
import { mockMemoryRecords } from "../data/memories";
import { livePages, rowOf } from "../data/pages";
import { ago, SEEDS } from "../data/automations/seed";

// The search of the Knowledge section (#3333, internal/portal/findall). A word
// that starts with "down" is one that a kind of thing did not answer for, and
// "meaning" one that only the words were compared for.

const PATH = "/api/v1/portal/search";
const MOST = 50;
const SHORTEST = 2;
const COUNTED = 20;

const refused = (detail: string) => HttpResponse.json({ type: "about:blank", title: "Bad Request", status: 400, detail }, { status: 400 });
const reads = () => globalThis.localStorage?.getItem("mock-persona") !== "analyst";

const found = (kind: FoundKind, id: string, name: string, text: string, more: Partial<Found> = {}): Found => ({ kind, id, name, text, tables: [], words: [], matched: [], ...more });

const RUN: Found[] = [
  found("call", "call-0041", "Daily sales by region, last 30 days", "SELECT region, sum(net_sales) FROM analytics.daily_sales WHERE day > date '2026-11-01' GROUP BY region", { by: ME, changed_at: "2026-12-20T09:12:00Z", path: "/activity/calls/call-0041" }),
  found("session", "ses-19", "Why returns went up in December", "Compared the returns of each store with the year before.", { by: ME, changed_at: "2026-12-18T15:40:00Z", path: "/activity/sessions/ses-19" }),
  found("connection", "acme-warehouse", "acme-warehouse", "The tables of the stores and of the website.", { path: "/connections/acme-warehouse" }),
  found("operation", "listRefunds", "List all refunds", "GET /v1/refunds of the Stripe API", { place: "Stripe" }),
  found("work", "WEB-12", "Say on the website how returns work", "Customers ask it on the phone.", { place: "Website relaunch", changed_at: "2026-12-10T10:00:00Z", path: "/projects/prj_web/work/WEB-12" }),
];

const everything = (): Found[] => [
  ...livePages().map((p) => { const row = rowOf(p); return found("page", p.id, p.title, p.summary || p.body.slice(0, 160), { reference: `mcp:knowledge_page:${p.id}`, place: row.project?.name, by: row.updated_by, changed_at: p.updated_at, path: `/knowledge/pages/${p.slug ?? p.id}` }); }),
  ...tableRows().map((t) => found("table", t.reference, t.name, t.description ?? "", { reference: t.reference, place: t.connection })),
  ...allDefinitions().map((d) => found(d.kind.startsWith("glossary") ? "term" : "tag", d.reference, d.name, d.aspects.description ?? "", { reference: d.reference })),
  ...mockInsights().filter((i) => reads() || i.found_by === ME).map((i) => found("insight", i.id, i.name, i.text, { status: i.status, by: i.found_by, changed_at: i.found_at, tables: i.tables })),
  ...mockMemoryRecords().map((m) => found("memory", m.id, m.name, m.text, { status: m.status, changed_at: m.since, tables: m.tables })),
  ...mockAssets.filter((a) => !a.deleted_at).map((a) => found("asset", a.id, a.name, a.description ?? "", { by: a.owner_email, changed_at: a.updated_at })),
  ...SEEDS.map((s) => found("automation", s.id, s.name, s.description ?? "", { changed_at: ago(s.changed) })),
  ...RUN,
];

const KINDS: FoundKind[] = ["page", "table", "term", "tag", "insight", "memory", "asset", "file", "prompt", "automation", "call", "session", "operation", "connection", "attribute", "feedback", "work"];

const holds = (item: Found, words: string[]) => words.every((w) => `${item.name}\n${item.text}`.toLowerCase().includes(w));

function kindsOf(items: Found[], words: string): KindFound[] {
  return KINDS.map((kind) => {
    const matched = items.filter((i) => i.kind === kind).length;
    return { kind, matched: Math.min(matched, COUNTED), more: matched > COUNTED, hidden: kind === "table" && words.includes("sales") ? 2 : 0, failed: kind === "asset" && words.startsWith("down") };
  });
}

/** What has one of the attributes asked for, as the lists of the portal find it. */
function withTerms(items: Found[], terms: string[]): Found[] {
  const sets = terms.map((t) => holding(t)).map((h) => new Set(typeof h === "string" ? [] : h.map((x) => x.id)));
  return items.filter((i) => sets.every((ids) => ids.has(i.id)));
}

export const knowledgeSearchHandlers = [
  http.get(`${PATH}/results`, ({ request }) => {
    const asked = new URL(request.url).searchParams;
    const q = (asked.get("q") ?? "").trim().toLowerCase();
    const terms = asked.getAll("attr");
    if (terms.length === 0 && q.length < SHORTEST) return refused(`Type at least ${SHORTEST} characters.`);
    const words = q.split(/\s+/).filter((w) => w && w !== "meaning");
    const all = withTerms(everything(), terms).filter((i) => holds(i, words));
    const kinds = kindsOf(all, q).map((k) => (k.failed ? { ...k, matched: 0 } : k));
    const failed = new Set(kinds.filter((k) => k.failed).map((k) => k.kind));
    const wanted = asked.getAll("kind");
    const first = (i: Found) => (words.every((w) => i.name.toLowerCase().includes(w)) ? 0 : 1);
    const items = all.filter((i) => !failed.has(i.kind) && (wanted.length === 0 || wanted.includes(i.kind))).sort((a, b) => first(a) - first(b)).slice(0, MOST).map((i) => ({ ...i, words, matched: terms.length ? ["Billing code: ACME-2041"] : [] }));
    return HttpResponse.json({ items, kinds, hidden: kinds.reduce((sum, k) => sum + k.hidden, 0), words_only: q.includes("meaning") });
  }),
  http.get(`${PATH}/kinds`, () => {
    const items = everything();
    const uncounted = new Set<FoundKind>(["call", "session", "operation"]);
    return HttpResponse.json({ kinds: KINDS.map((kind) => ({ kind, ...(!uncounted.has(kind) && { count: items.filter((i) => i.kind === kind).length }) })) });
  }),
];
