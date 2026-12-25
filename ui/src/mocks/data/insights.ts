import { agentSessions } from "./audit";
import type { InsightDetail, InsightKind, InsightStatus, RelatedPage, Sureness, TableNow } from "@/api/portal/hooks/insights";

// Insights in every state a page of theirs can be in (#3338, #3339).

const MINUTE = 60_000;
const DAY = 24 * 60 * MINUTE;
export const ME = "sarah.chen@example.com";
const [LISA, DAVID, MARCUS, EMILY, PRIYA, OLIVIA] = ["lisa.chang", "david.park", "marcus.johnson", "emily.watson", "priya.patel", "olivia.brooks"].map((n) => `${n}@example.com`) as [string, string, string, string, string, string];

export const ago = (days: number) => new Date(Date.now() - days * DAY).toISOString();
export const tableOf = (path: string) => ({ reference: `mcp:dataset:(trino,acme-warehouse,iceberg.${path})`, name: path.split(".")[1]! });

const RECEIPTS = tableOf("retail.receipts_daily");
const RETURNS = tableOf("retail.returns_by_store");
const STORES = tableOf("retail.stores");
const COSTS = tableOf("finance.store_costs");
const OLD_SALES = tableOf("retail.sales_2024_old");
export const LONG_TABLE = tableOf("analytics.regional_performance_by_quarter_and_sales_channel_with_returns_v2");
const TABLES = [RECEIPTS, RETURNS, STORES, COSTS];

/** The first sentence, as the server cuts it. */
export function firstSentence(text: string): string {
  const plain = text.replace(/[*`#>]/g, "").trim();
  const first = (/^.+?[.!?](?=\s|$)/s.exec(plain)?.[0] ?? plain).replace(/\.$/, "");
  return first.length > 200 ? `${first.slice(0, 199).trim()}…` : first;
}

type Extra = Partial<Omit<InsightDetail, "id" | "text" | "kind" | "sure" | "status" | "may">>;

const mayOf = (status: InsightStatus, mine: boolean, back: boolean): InsightDetail["may"] => ({
  correct: mine && (status === "waiting" || status === "declined"),
  take_back: mine && status === "waiting" && !back,
  approve: status === "waiting",
  decline: status === "waiting" || status === "approved",
  outdate: status === "waiting" || status === "applied",
});

let made = 0;

/** The session that saved an insight, one that the recorded calls have too. */
export const savedIn = (id: string) => agentSessions[Number(id.replace(/\D/g, "")) % agentSessions.length]!;

function insight(text: string, kind: InsightKind, sure: Sureness, status: InsightStatus, days: number, foundBy: string, more: Extra = {}): InsightDetail {
  const back = more.came_back ?? false;
  return {
    id: `insight-${++made}`, text, name: firstSentence(text), name_is_all: firstSentence(text) === text.replace(/\.$/, "").trim(),
    kind, sure, status, tables: [RECEIPTS], hidden_tables: 0, found_by: foundBy, found_at: ago(days), since: ago(days), came_back: back, version: `v${made}`,
    columns: [], suggested: [], decided_soon: true, may: mayOf(status, foundBy === ME, back), session: foundBy === ME ? savedIn(`insight-${made}`) : undefined,
    reviewed_by: more.decision?.by, ...more,
  };
}

const LONG = "The number of receipts for stores that opened during the last fiscal year is lower than what their managers report, because the first two weeks after an opening are kept in a separate table until the store has been checked by the finance team. ";

const written: InsightDetail[] = [
  insight("The column **amount** in `receipts_daily` holds the price before tax. Reports that call it “what the customer paid” are about 8 percent too low.", "correction", "high", "waiting", 41.2, DAVID, {
    columns: [{ urn: RECEIPTS.reference, column: "amount", relevance: "the price before tax" }, { urn: RECEIPTS.reference, column: "tax", relevance: "has to be added" }],
    suggested: [{ action_type: "update_description", target: "amount", detail: "The price before tax, in US dollars. Add tax for what the customer paid." }],
  }),
  insight("Store 17 has no sales on Mondays because it is closed, not because data is missing.", "business_context", "high", "waiting", 29.1, MARCUS, { tables: [RECEIPTS, STORES] }),
  insight("Forty-one stores have costs in `store_costs`. The others are paid by their owners.", "data_quality", "medium", "waiting", 12.3, EMILY, { tables: [COSTS] }),
  insight("Gift cards sold in December are counted as sales in January.", "correction", "medium", "waiting", 6.4, LISA, {
    came_back: true,
    written: { where: [{ reference: "mcp:knowledge_page:kp-seed-1", kind: "page", name: "How gift cards work" }], undone: { by: ME, at: ago(1.2), reason: "It is only true for cards that are sold in stores." } },
  }),
  insight("The nightly load of receipts is done by 5 AM on most days, and by 9 AM after a holiday.", "general", "low", "waiting", 7.6, OLIVIA, { since: ago(0.09), declined_before: { by: LISA, at: ago(6.2), note: "“Most days” is not enough. What about Mondays?" } }),
  insight(LONG.repeat(6).trim(), "usage_guidance", "low", "waiting", 3.2, PRIYA, { tables: [LONG_TABLE, RECEIPTS, RETURNS, STORES, COSTS, OLD_SALES], hidden_tables: 2 }),
  insight("Four in ten returns without a receipt are shoes. Seen in the last quarter, in every region but the West.\n\n- Shoes come back most in January.\n- See [the numbers](https://example.com/returns).", "data_quality", "medium", "waiting", 0.2, ME, { tables: [RETURNS], suggested: [{ action_type: "add_curated_query", target: "returns_by_store", detail: "Returns without a receipt, by kind", query_sql: "SELECT kind, count(*) FROM returns_by_store WHERE receipt IS NULL GROUP BY kind" }] }),
  insight("A sale counts on the day it is paid, not on the day it is collected.", "business_context", "high", "approved", 8.3, ME, { decision: { by: LISA, at: ago(3.4) } }),
  insight("`stores` and `store_costs` belong together by `store_id`, and by nothing else.", "relationship", "high", "approved", 10, DAVID, { tables: [STORES, COSTS], decision: { by: ME, at: ago(2), note: "I checked it with the finance team." } }),
  insight("The fiscal year starts on February 1.", "business_context", "high", "applied", 60, ME, {
    tables: [], decision: { by: LISA, at: ago(58) },
    written: { at: ago(57), by: LISA, where: [{ reference: "mcp:glossary_term:fiscal-year", kind: "term", name: "Fiscal year" }, { reference: "mcp:knowledge_page:kp-seed-1", kind: "page", name: "Revenue recognition" }], change: "change-12" },
  }),
  insight("Returns double in the week after a holiday.", "data_quality", "high", "applied", 20, EMILY, {
    tables: [RETURNS], decision: { by: ME, at: ago(18) },
    written: { at: ago(17), by: LISA, where: [{ reference: "mcp:knowledge_page:kp-seed-2", kind: "page", name: "Returns without a receipt" }], change: "change-3" },
  }),
  insight("Visits are counted twice in the North.", "data_quality", "low", "declined", 15, ME, { tables: [STORES], decision: { by: LISA, at: ago(14), note: "This was put right in May. Look at the numbers since then, and say which store it is about." } }),
  insight("Nobody uses `sales_2024_old`.", "enhancement", "medium", "declined", 25, OLIVIA, { tables: [OLD_SALES], decision: { by: DAVID, at: ago(21) } }),
  insight("Weekly numbers start on Monday, not on Sunday.", "usage_guidance", "high", "outdated", 90, ME, { tables: [], decision: { by: LISA, at: ago(30), note: "It is on the page now." }, replaced_by: { reference: "mcp:knowledge_page:kp-seed-1", kind: "knowledge_page", name: "How we count a week" } }),
];

const SAYS = ["Prices in the East are changed on Tuesdays", "The store in the station closes at 6 PM", "Deliveries on Saturdays are booked on Monday", "The West sells no garden goods", "Staff discounts are in the column discount", "Online orders have the store number 900"];
const PEOPLE = [LISA, DAVID, MARCUS, EMILY, PRIYA, OLIVIA, ME];
const pick = <T,>(list: readonly T[], i: number): T => list[i % list.length]!;

const more = Array.from({ length: 78 }, (_, i) => {
  const status = pick(["waiting", "approved", "applied", "declined", "outdated", "waiting"] as const, i);
  const days = 5 + i * 1.7;
  return insight(`${pick(SAYS, i)}, since ${pick(["January", "March", "June", "October"], i >> 1)}.`, pick(["correction", "business_context", "general", "enhancement"] as const, i), pick(["high", "medium", "low"] as const, i), status, days, pick(PEOPLE, i), {
    tables: [pick(TABLES, i)],
    decision: status === "waiting" ? undefined : { by: pick(PEOPLE, i + 3), at: ago(days - 3), note: status === "declined" ? "The numbers say something else." : undefined },
    written: status === "applied" ? { at: ago(days - 4), by: LISA, where: [{ reference: pick(TABLES, i).reference, kind: "table", name: pick(TABLES, i).name }] } : undefined,
  });
});

let insights = [...written, ...more];

/** An insight nobody took back. */
export const mockInsights = () => insights;
export const mockInsight = (id: string) => insights.find((i) => i.id === id);

/** Changes one, and answers what puts it back. */
export function changeInsight(id: string, change: Extra & Partial<Pick<InsightDetail, "text" | "kind" | "status">>): () => void {
  const before = mockInsight(id)!;
  const status = change.status ?? before.status;
  const text = change.text ?? before.text;
  const next = { ...before, ...change, name: firstSentence(text), name_is_all: firstSentence(text) === text.replace(/\.$/, "").trim(), version: `v${++made}`, may: mayOf(status, before.found_by === ME, false) };
  next.reviewed_by = next.decision?.by;
  insights = insights.map((i) => (i.id === id ? next : i));
  return () => { insights = insights.map((i) => (i.id === id ? before : i)); };
}

export function takeInsightBack(id: string): () => void {
  const before = insights;
  insights = insights.filter((i) => i.id !== id);
  return () => { insights = before; };
}

const ROWS: Record<string, number | undefined> = { receipts_daily: 2_140_000, returns_by_store: 84_000, stores: 229, store_costs: 19_680 };

export const mockTableNow = (table: InsightDetail["tables"][number]): TableNow =>
  table.name === OLD_SALES.name ? { ...table, state: "deleted", deleted_at: ago(22) } : { ...table, state: ROWS[table.name] === undefined ? "unknown" : "exists", rows: ROWS[table.name] };

const PAGES: RelatedPage[] = [
  { id: "kp-seed-1", title: "How we count a sale", heading: "What counts", text: "A sale counts on the day it is paid. The price is the one the customer paid, with tax.", changed_by: LISA, changed_at: ago(16) },
  { id: "kp-seed-2", title: "Returns without a receipt", heading: "What people bring", text: "Most of it is clothing and shoes. Look for the label, and ask whether there is a card or an email address with", cut: true, changed_by: EMILY, changed_at: ago(40) },
];

export const mockRelatedPages = (i: InsightDetail) => (i.tables.some((t) => t.name === "receipts_daily") ? PAGES : []);
