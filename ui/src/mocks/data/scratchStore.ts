import type { FirstRows, ScratchColumn, ScratchDetail, TableFile } from "@/api/tables/scratch";
import type { Compared } from "@/api/tables/reconcile";
import { mockAgo as ago } from "./access";
import { MOCK_ME as ME } from "./accessPeople";

// Scratch tables in every state (#3430 to #3432).

const LISA = "lisa.chang@example.com";
const DAVID = "david.park@example.com";
const MARCUS = "marcus.johnson@example.com";
/** She cannot sign in any more. */
const GONE = "emily.watson@example.com";

const TEXT = "VARCHAR";
const text = (...names: string[]): ScratchColumn[] => names.map((name) => ({ name, type: TEXT }));
const TARGETS = [["Harbor Street", "North", "2019-04-01", "48200.50"], ["Old Town", "South", "2021-09-15", "39950.00"], ["Lake View", "North", "2016-02-20", "51000.00"], ["Station", null, "2024-11-08", "27300.00"], ["Mill Road", "East", "2012-06-30", "44125.75"]];

export type MockTable = Omit<ScratchDetail, "may_change"> & { first: (string | null)[][]; total?: number };

export const MOCK_NO_USES = { data: [], total: 0, hidden: 0, hidden_automations: 0, hidden_prompts: 0 };

function table(id: string, name: string, file: string, more: Partial<MockTable> = {}): MockTable {
  const t: MockTable = {
    id, name, full_name: `scratch.uploads.${name}`, connection: "Warehouse", source: { kind: "resource", id: "res-008", name: file, missing: false, may_open: true }, state: "ok", version: 5, newest_version: 5, follows: true, may_correct: false,
    columns: 0, made_by: ME, made_at: ago(2), format: "csv", declared_columns: text("store", "district", "opened", "sales_target"), header_line: true, own_columns: false, all_text: false, corrects_file: false, base_version: "1",
    used_by: MOCK_NO_USES, first: TARGETS, total: 184, ...more,
  };
  t.columns = t.declared_columns.length;
  return t;
}

const LONG = "regional_operations_weekly_sales_by_store_region_and_district_with_returns_exchanges_gift_cards";
const HOOK_COLUMNS: ScratchColumn[] = [{ name: "received_at", type: "timestamp(6)" }, { name: "landed_at", type: "timestamp(6)" }, ...text("event_id", "event_type", "key", "content_hash", "replica", "payload", "dt", "hour", "minute")];
const uses = (...names: string[]) => ({ ...MOCK_NO_USES, data: names.map((name, i) => ({ kind: "automation" as const, id: `script-00${i + 1}`, name, href: `/portal/automations/script-00${i + 1}`, schedules: i % 3 === 2 ? undefined : ["Weekdays at 8:00 AM, Los Angeles time"] })), total: names.length });

const crafted = (): MockTable[] => [
  table("reg_2f1c8a", "analyst_store_targets_2027", "Store targets 2027.csv", { description: "What each store should sell in 2027. Finance sets the targets in November.", used_by: uses("nightly-revenue-sync") }),
  table("reg_7b3d90", "analyst_glossary", "Glossary.csv", { source: { kind: "resource", id: "res-015", name: "Glossary.csv", missing: false, may_open: true }, state: "older", version: 3, follows: false, declared_columns: text("term", "meaning"), first: [["Margin", "Sales minus cost"]], total: 1, made_at: ago(43) }),
  table("reg_e19c42", "analyst_seasonal_factors", "Seasonal factors.csv", { state: "stuck", version: 7, newest_version: 8, may_correct: true, reason: "3 rows have a line break inside a value (in the column “store”).", made_at: ago(60) }),
  table("reg_c71b45", LONG, "The weekly sales of every store by region and by district with returns, exchanges and gift cards.csv", { made_by: GONE, version: 118, newest_version: 1204, follows: false, state: "older", declared_columns: Array.from({ length: 512 }, (_, i) => ({ name: `value_${i + 1}`, type: i % 3 === 0 ? "BIGINT" : TEXT })), first: Array.from({ length: 5 }, (_, r) => Array.from({ length: 512 }, (_x, c) => String((c * 37 + r * 11) % 997))), total: 4_120_388, copy_reason: "its columns have types", own_columns: true, used_by: { ...uses(...Array.from({ length: 14 }, (_, i) => `Report for region ${i + 1}`)), total: 17, hidden: 3, hidden_automations: 2, hidden_prompts: 1 }, made_at: ago(300) }),
  table("reg_survey", "analyst_customer_survey", "Customer survey.jsonl", { format: "jsonl", made_by: LISA, declared_columns: [{ name: "customer_id", type: "BIGINT" }, { name: "score", type: "DOUBLE" }, { name: "answered_at", type: TEXT }, { name: "would_come_back", type: "BOOLEAN" }, { name: "comment", type: TEXT }], first: [["88102", "4.5", "2026-12-01 09:12:44", "true", "Quick at the till"], ["88103", "3", "2026-12-01 09:30:02", "false", "No parking"], ["88107", "5", "2026-12-01 10:04:19", "true", "Friendly people"], ["88110", null, "2026-12-01 10:41:55", null, null]], total: 12_904, made_at: ago(10), description: "Answers to the survey after a purchase, one line for each customer." }),
  table("reg_oldlines", "analyst_visits", "Visits.jsonl", { format: "jsonl", all_text: true, declared_columns: text("visit_id", "store", "at"), first: [["1", "Old Town", "2026-01-04"]], total: 1, made_at: ago(400) }),
  table("reg_copy02", "analyst_receipts_december", "Receipts December.csv.gz", { state: "making", percent: 40, declared_columns: [], first: [], made_at: ago(0.005), copy_reason: "the file is large" }),
  table("reg_updating", "analyst_receipts_november", "Receipts November.csv.gz", { state: "updating", percent: 72, version: 4, made_at: ago(30), copy_reason: "the file is large" }),
  table("reg_copy03", "analyst_price_list_spring", "Price list spring.csv", { state: "failed", reason: "Line 8,214 has 5 values, and the first line names 4.", declared_columns: [], first: [], made_at: ago(1) }),
  table("reg_a04e12", "stores_holiday_hours", "Holiday hours.csv", { state: "file_gone", version: 0, newest_version: 0, source: { kind: "resource", id: "res-deleted", name: "Holiday hours.csv", missing: true, may_open: false }, format: undefined, declared_columns: text("store", "day", "opens", "closes", "note"), made_at: ago(110) }),
  table("reg_budget", "finance_budget_2026", "Budget 2026.parquet", { source: { kind: "asset", id: "ast-008", name: "Budget 2026.parquet", missing: false, may_open: true }, format: "parquet", state: "pinned", version: 2, newest_version: 2, follows: false, made_by: DAVID, declared_columns: [{ name: "cost_center", type: TEXT }, { name: "month", type: "DATE" }, { name: "amount", type: "DOUBLE" }], first: [["Stores", "2026-01-01", "125000.0"]], total: 288, made_at: ago(146) }),
  table("reg_empty", "analyst_store_openings", "Store openings.csv", { declared_columns: [], first: [], total: 0, made_at: ago(5) }),
  table("reg_wh_email", "webhook_email_events", "email-events", { connection: "Reports", full_name: "reports.uploads.webhook_email_events", source: { kind: "webhook", id: "email-events", name: "email-events", missing: false, may_open: true }, state: "live", version: 0, newest_version: 0, follows: false, format: "parquet", made_by: MARCUS, declared_columns: HOOK_COLUMNS, first: Array.from({ length: 5 }, (_, i) => [`2026-12-22 22:0${7 - i}:10`, `2026-12-22 22:0${7 - i}:11`, `e-${90211 - i}`, "email.received", String(7741 - i), "b81f", `web-${(i % 2) + 1}`, `{"subject":"Order ${7741 - i}"}`, "2026-12-22", "22", `0${7 - i}`]), total: undefined, made_at: ago(31), description: "Mail that arrives at the address of the shop." }),
];

const PEOPLE = [ME, LISA, DAVID, MARCUS];
const more = (): MockTable[] => Array.from({ length: 50 }, (_, i) => table(`reg_region_${i + 1}`, `${["analyst", "finance", "stores"][i % 3]}_${["sales", "returns", "orders", "visits"][i % 4]}_region_${i + 1}`, `Region ${i + 1}.csv`, { made_by: PEOPLE[i % 4], state: i % 7 ? "ok" : "older", version: i % 7 ? 3 : 2, newest_version: 3, follows: i % 7 !== 0, made_at: ago(12 + i * 6) }));

const FILES: TableFile[] = ([
  ["resource", "res-openings", "Store openings.csv", 24_000, "csv"], ["asset", "ast-weekly", "Weekly sales by store.csv", 1_200_000, "csv"], ["resource", "res-torn", "Exchange rates.csv", 9_000, "csv"], ["resource", "res-vendors", "Vendor list.jsonl", 310_000, "jsonl"],
  ["asset", "ast-stock", "Stock today.parquet", 48_000_000, "parquet"], ["resource", "res-plan", "Plan for the spring.xlsx", 90_000, undefined], ["resource", "res-photo", "Team photo.jpg", 2_000_000, undefined],
] as const).map(([kind, id, name, size_bytes, format], i) => ({ kind, id, name, file_name: name.toLowerCase().replace(/ /g, "-"), size_bytes, changed_at: ago(i + 1), format, reason: format ? undefined : "Only CSV, JSON lines and Parquet files" }));

const place = (i: number) => `s3://acme-files/resources/res_9f1c${i}/v${(i % 4) + 1}/`;
const LEFT = ["price_list", "old_targets", "store_test", "survey", "returns_copy"];

function found(tables: MockTable[]): Record<string, Compared> {
  const row = (t: MockTable) => ({ ...t, may_change: true });
  const registration = (t: MockTable, i: number) => ({ id: t.id, table: t.name, source_kind: t.source.kind, location: place(i), registered_by: t.made_by });
  const missing = [table("reg_5d11", "finance_price_list", "Budget draft.csv", { made_by: LISA }), table("reg_wh01", "finance_old_targets", "Returns", { source: { kind: "webhook", id: "returns", name: "Returns", missing: false, may_open: true } })];
  const moved = tables.find((t) => t.id === "reg_budget")!;
  return {
    Warehouse: {
      connection: "Warehouse", truncated: false,
      orphans: LEFT.map((name, i) => ({ table: `analyst_${name}`, location: place(i), provable: i !== 2, source: i === 2 ? undefined : { kind: "resource", id: `res_9f1c${i}`, name: ["Price list.csv", "Targets 2025.csv", "", "Survey.csv", "Old list.csv"][i]!, exists: i % 2 === 1 } })),
      missing: missing.map((t, i) => ({ registration: registration(t, i), table: row(t), provable: t.source.kind !== "webhook" })),
      // The last one has no entry in the list of tables.
      drifted: [{ registration: registration(moved, 1), table: row(moved), location: place(6) }, { registration: { ...registration(moved, 2), id: "tbl_lost" }, location: place(7) }],
    },
    Reports: { connection: "Reports", truncated: false, orphans: [], missing: [], drifted: [] },
  };
}

function start() {
  const tables = [...crafted(), ...more()];
  return { tables, found: found(tables), files: FILES, corrected: new Set<string>() };
}

export const mockScratch = start();
export const mockResetScratch = () => void Object.assign(mockScratch, start());

const PLAIN = 100;
/** Example query. None while the table is not made. */
export function mockQueryOf(t: MockTable): string | undefined {
  if (t.state === "making" || t.state === "failed") return undefined;
  if (t.source.kind === "webhook") return `SELECT received_at, json_extract_scalar(payload, '$.subject') AS subject\nFROM ${t.full_name}\nLIMIT ${PLAIN}`;
  const names = t.declared_columns.slice(0, 4).map((c) => (c.name === "sales_target" && c.type === TEXT ? "CAST(sales_target AS DOUBLE) AS sales_target" : c.name));
  return `SELECT ${names.join(", ") || "*"}\nFROM ${t.full_name}\nLIMIT ${PLAIN}`;
}

export const mockRowsOf = (t: MockTable): FirstRows => ({ columns: t.declared_columns, rows: t.first.slice(0, 5), total: t.total });
