import type { Aspects, Column, DefinitionKind, Hop, SchemaDocument } from "@/api/portal/catalog";
import { ago, LONG_TABLE, ME, tableOf } from "./insights";

// The tables, operations and definitions that the data catalog of the mock
// portal starts with (#3342 to #3348): in every state that a page shows.

export interface SeedTable {
  reference: string;
  connection_kind: string;
  connection: string;
  path: string;
  name: string;
  type: string;
  schema_document?: string;
  columns: Column[];
  aspects: Aspects;
  removed_at?: string;
  /** Only an administrator reaches its connection. */
  closed?: boolean;
}

export interface SeedDefinition {
  id: string;
  reference: string;
  kind: DefinitionKind;
  slug: string;
  name: string;
  parent?: string;
  aspects: Aspects;
}

const [LISA, DAVID, MARCUS] = ["lisa.chang@example.com", "david.park@example.com", "marcus.johnson@example.com"] as const;

type Col = [name: string, type: string, aspects?: Aspects];
const columns = (list: Col[]): Column[] => list.map(([name, data_type, aspects = {}], i) => ({ name, data_type, ordinal: i + 1, nullable: i > 0, aspects: { ...aspects } }));

const WAREHOUSE = "acme-warehouse";
type More = Partial<Omit<SeedTable, "reference" | "path" | "name" | "columns" | "aspects">>;

function table(connection: string, path: string, cols: Col[], aspects: Aspects = {}, more: More = {}): SeedTable {
  const kind = more.connection_kind ?? "trino";
  return { reference: `mcp:dataset:(${kind},${connection},${path})`, connection_kind: kind, connection, path, name: path.split(".").pop()!, type: "table", columns: columns(cols), aspects, ...more };
}

const lake = (name: string, cols: Col[], aspects?: Aspects, more?: More) => table(WAREHOUSE, `iceberg.${name}`, cols, aspects, more);

const T = { revenue: "mcp:glossary_term:t1", net: "mcp:glossary_term:t2", store: "mcp:glossary_term:t3", back: "mcp:glossary_term:t4", receipt: "mcp:glossary_term:t6", week: "mcp:glossary_term:t7" };

const LONG_TEXT = `${"Each row is one receipt from a till or the online shop, as it was printed. ".repeat(30)}\n\n## What is left out\n\n- Receipts that were cancelled at the till\n- Test receipts of the training store, number 990\n\n| Source | Since |\n|---|---|\n| Tills | 2019 |\n| Online shop | 2021 |\n`;

const RECEIPT_COLUMNS: Col[] = [
  ["receipt_id", "varchar", { description: "The number on the receipt. It is used once.", tags: ["key"] }],
  ["store_id", "varchar", { description: "The store that sold it. It belongs to `stores.store_id`.", tags: ["key"], glossary_terms: [T.store] }],
  ["sold_at", "timestamp(3)", { description: "When it was paid, in the time of the store." }],
  ["amount", "decimal(12,2)", { description: "The price before tax, in US dollars. Add `tax` for what the customer paid.", glossary_terms: [T.revenue] }],
  ["tax", "decimal(12,2)", { description: "Sales tax of the state." }],
  ["reason", "varchar", { glossary_terms: [T.back] }],
  ["email", "varchar", { description: "The address the receipt was sent to, if the customer gave one.", tags: ["personal data"] }],
  ["till", "integer"],
  ["cashier_id", "varchar", { tags: ["personal data"] }],
  ["paid_with", "varchar", { description: "“card”, “cash” or “gift card”." }],
  ["discount", "decimal(12,2)"],
  ["loaded_at", "timestamp(3)"],
];

const NOTES: Aspects["context_documents"] = [
  { id: "note-1", title: "How to add up amounts", category: "Calculations", content: "Add **amount** for sales before tax. Leave out rows with a `reason`: those are returns, and their amount is negative." },
  { id: "note-2", title: "The first two weeks of a store", category: "Known gaps", content: "A new store is missing here until the finance team has checked it. See [the list of openings](https://example.com/openings)." },
];

/** What the warehouse and the services hold. */
export const seedTables: SeedTable[] = [
  { ...lake("retail.receipts_daily", RECEIPT_COLUMNS, {
    description: "Every receipt from the tills and the online shop, one row each. Loaded each night, and complete by 5 AM.\n\nReturns are here too, with a **negative** amount.",
    tags: ["checked", "daily", "finance"], glossary_terms: [T.revenue, T.receipt], domain: "mcp:domain:d1",
    owners: [{ owner: DAVID, type: "technical_owner" }, { owner: ME, type: "business_owner" }],
    custom_properties: { "Loaded at": "5:10 AM", "Rows are kept for": "7 years" }, context_documents: NOTES,
  }) },
  lake("retail.returns_by_store", [["store_id", "varchar", { glossary_terms: [T.store] }], ["day", "date", { description: "The day it came back." }], ["kind", "varchar"], ["receipt", "varchar"], ["amount", "decimal(12,2)", { glossary_terms: [T.back] }]], { description: "Returns for each store and day.", tags: ["daily", "retuns"], glossary_terms: [T.back], domain: "mcp:domain:d1", owners: [{ owner: DAVID, type: "technical_owner" }] }),
  lake("retail.stores", [["store_id", "varchar", { description: "The number of the store.", tags: ["key"], glossary_terms: [T.store] }], ["name", "varchar", { description: "What is on the sign." }], ["city", "varchar"], ["opened_on", "date", { description: "The first day of sales." }], ["manager_email", "varchar", { tags: ["personal data"] }]], { description: "All stores that were ever open, one row each.", tags: ["checked"], glossary_terms: [T.store], domain: "mcp:domain:d1", owners: [{ owner: LISA, type: "data_steward" }] }),
  lake("finance.store_costs", [["store_id", "varchar"], ["month", "date"], ["rent", "decimal(12,2)"], ["staff", "decimal(12,2)"]], { description: "Rent and staff of each store by month.", tags: ["finance"], domain: "mcp:domain:d3", owners: [{ owner: MARCUS, type: "business_owner" }] }),
  lake("retail.sales_2024_old", [["store_id", "varchar"], ["amount", "decimal(12,2)"]], { description: "Sales of 2024, before the tills were replaced.", tags: ["old", "returns"], domain: "mcp:domain:d1" }, { removed_at: ago(12) }),
  { ...lake(`analytics.${LONG_TABLE.name}`, Array.from({ length: 64 }, (_, i): Col => [`quarter_${i + 1}_revenue_of_all_sales_channels_after_returns_and_discounts`, "decimal(18,4)", i % 3 ? {} : { description: `Sum for quarter ${i + 1}.` }]), { description: LONG_TEXT, tags: ["checked", "weekly", "finance", "personal data", "old", "used by the board", "quarterly figures of the regions"], domain: "mcp:domain:d3", owners: [LISA, DAVID, MARCUS, ME, "a.name.that.is.far.too.long.for.any.column@subsidiary.example.com"].map((owner) => ({ owner, type: "data_steward" })) }) },
  table(WAREHOUSE, "analytics.public.daily_sales", [
    ["sale_date", "date", { description: "Calendar date of the sale." }], ["store_id", "varchar", { description: "Store identifier." }],
    ["revenue", "decimal(12,2)", { description: "Gross revenue in USD.", glossary_terms: [T.revenue] }], ["customer_email", "varchar", { description: "Customer email.", tags: ["pii"] }],
  ], {
    description: "Daily aggregated sales by store and product category.", tags: ["certified", "finance"], glossary_terms: [T.revenue], owners: [{ owner: ME, type: "technical_owner" }], domain: "mcp:domain:d1",
    custom_properties: { refresh: "daily 02:00 UTC" }, context_documents: [{ id: "doc-1", title: "How revenue is counted", content: "Revenue is recognized on the **sale date**, not the ship date.", category: "definition" }],
  }),
  table("acme-legacy", "analytics.public.daily_sales", [["sale_date", "date"], ["revenue", "decimal(12,2)"]], { description: "Daily aggregated sales by store and product category." }, { removed_at: ago(40) }),
  table(WAREHOUSE, "analytics.public.customers", [["customer_id", "bigint", { description: "Primary key." }], ["email", "varchar", { description: "Email address.", tags: ["pii"] }]], { description: "Customer master with contact and lifecycle fields.", tags: ["pii", "personal data"], domain: "mcp:domain:d2" }),
  table(WAREHOUSE, "raw.events.clickstream", [["event_id", "varchar"], ["occurred_at", "timestamp(3)"]], { description: "Raw clickstream events ingested from the web tier." }),
  lake("finance.salaries", [["person_id", "varchar"], ["amount", "decimal(12,2)"]], { description: "What each person is paid.", tags: ["finance", "personal data"], domain: "mcp:domain:d3" }, { closed: true }),
  lake("finance.contracts", [["person_id", "varchar"], ["since", "date"]], { tags: ["personal data"], domain: "mcp:domain:d3" }, { closed: true }),
  table("billing", "listInvoices", [["id", "string"], ["amount_due", "integer"]], {}, { connection_kind: "api", type: "api_operation", schema_document: 'mcp:schema_document:(api,billing,"openapi.json")' }),
  table("shop", "orders", [], { description: "Orders of the online shop, by customer or by day." }, { connection_kind: "graphql", type: "graphql_operation" }),
];

const SUBJECTS = ["orders", "deliveries", "prices", "suppliers", "gift_cards", "visits", "shifts", "stock", "campaigns", "complaints"];
const SPANS = ["hourly", "daily", "weekly", "monthly", "by_region", "by_store", "archive"];

/** Enough for a second page. */
seedTables.push(...SUBJECTS.flatMap((subject, i) => SPANS.map((span, j) => {
  const known = (i + j) % 3 !== 0;
  return lake(`${j % 2 ? "sales" : "supply"}.${subject}_${span}`, [["id", "varchar", known ? { description: "Used once.", tags: ["key"] } : {}], ["day", "date"], ["count", "bigint"]], {
    ...(known && { description: `${subject[0]!.toUpperCase()}${subject.slice(1).replace("_", " ")}, ${span.replace("_", " ")}.` }),
    ...(j === 1 && { tags: ["daily"] }), ...(i % 4 === 0 && { domain: "mcp:domain:d4" }),
  });
})));

const by = (kind: DefinitionKind, id: string, name: string, description = "", parent = ""): SeedDefinition => ({
  id, kind, name, reference: kind === "tag" ? `mcp:tag:${name}` : `mcp:${kind}:${id}`, slug: name.toLowerCase().replace(/[^a-z0-9]+/g, "-"),
  ...(parent && { parent: `mcp:glossary_node:${parent}` }), aspects: description ? { description } : {},
});

const LONG_NAME = "Revenue of all sales channels after returns, discounts, gift cards and the deposits that were not given back";

export const seedDefinitions: SeedDefinition[] = [
  by("glossary_node", "n1", "Finance", "Revenue, billing and what is reported."), by("glossary_node", "n2", "Billing", "", "n1"), by("glossary_node", "n3", "In the store", "Words that are used at the till and in the stock room."),
  by("glossary_node", "n4", "Goods", "", "n3"), by("glossary_node", "n5", "Shoes", "", "n4"), by("glossary_node", "n6", "People"),
  by("glossary_term", "t1", "Revenue", "Gross sales before returns and discounts, in US dollars.", "n1"),
  by("glossary_term", "t2", "Net sales", "Sales minus returns and discounts, before tax.\n\nThe tax of the state is never part of it. See [the finance manual](https://example.com/manual).", "n1"),
  by("glossary_term", "t3", "Store", "A place with at least one till. The online shop is store 900.", "n3"),
  by("glossary_term", "t4", "Return", "Something a customer brings or sends back, for money or for a gift card. An exchange is not a return since May.", "n3"),
  by("glossary_term", "t5", "Return", "What is sent back to a supplier.", "n4"), by("glossary_term", "t6", "Receipt", "", "n3"),
  by("glossary_term", "t7", "Week", "Monday to Sunday."), by("glossary_term", "fiscal-year", "Fiscal year", "It starts on February 1.", "n1"),
  by("glossary_term", "t8", LONG_NAME, LONG_TEXT, "n2"),
  ...Array.from({ length: 14 }, (_, i) => by("glossary_term", `size-${i + 1}`, `Shoe size ${i + 34}`, i % 3 ? `Fits a foot of ${215 + i * 7} millimeters.` : "", "n5")),
  by("tag", "certified", "certified", "Reviewed and approved by the data team."), by("tag", "checked", "checked", "Somebody has compared it with the source this year."), by("tag", "daily", "daily", "Loaded each night."),
  by("tag", "finance", "finance"), by("tag", "key", "key", "Names one row, or belongs to the key of another table."), by("tag", "old", "old", "Nobody loads it any more."),
  by("tag", "personal", "personal data", "Names a person, or says how to reach one."), by("tag", "pii", "pii", "Contains personally identifiable information."), by("tag", "returns", "returns", "Goods that came back."), by("tag", "weekly", "weekly"),
  by("domain", "d1", "Sales", "Orders, stores and the revenue they bring in."), by("domain", "d2", "Marketing"), by("domain", "d3", "Finance", "Costs, contracts and reports to the board."), by("domain", "d4", "Supply", "What comes into the stores, and from whom."),
  by("data_product", "p1", "Daily revenue", "The daily sales roll-up that finance reports from."), by("data_product", "p2", "Sales by store", "Checked every Monday by the finance team."),
];

/** The tables of each data product, which a table itself does not name. */
export const seedProducts: Record<string, string[]> = {
  "mcp:data_product:p1": [tableOf("retail.receipts_daily").reference, `mcp:dataset:(trino,${WAREHOUSE},analytics.public.daily_sales)`],
  "mcp:data_product:p2": [tableOf("retail.receipts_daily").reference, tableOf("retail.stores").reference],
};

const hop = (source: string, target: string, depth = 1): Hop => ({ source, target, writer_kind: "query", written_by: "etl@example.com", written_at: ago(1), depth });
const RECEIPTS = tableOf("retail.receipts_daily").reference;
const SALES = `mcp:dataset:(trino,${WAREHOUSE},analytics.public.daily_sales)`;

export const seedLineage: Hop[] = [
  hop(`mcp:dataset:(trino,${WAREHOUSE},raw.events.clickstream)`, SALES), hop(tableOf("retail.stores").reference, RECEIPTS), hop(tableOf("sales.orders_daily").reference, RECEIPTS),
  hop(RECEIPTS, tableOf("retail.returns_by_store").reference), hop(RECEIPTS, SALES), hop(RECEIPTS, LONG_TABLE.reference),
];

export const seedSchema: SchemaDocument = {
  id: "sd1", reference: 'mcp:schema_document:(api,billing,"openapi.json")', connection_kind: "api", connection: "billing", filename: "openapi.json", mime_type: "application/json",
  size_bytes: 184_322, version: 3, updated_at: ago(11), content: '{"openapi":"3.0.3","info":{"title":"Billing","version":"1"}}',
};
