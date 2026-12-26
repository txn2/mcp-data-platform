import type { Param } from "@/api/automations/one";

// What the automations of the mock portal ask for: usual ones, every kind of
// value, very many, and long names.

const STORES = ["North", "South", "East", "West", "Central"];
const CURRENCIES = ["US dollar", "Euro", "British pound", "Canadian dollar", "Japanese yen", "Swiss franc", "Mexican peso", "Swedish krona", "Danish krone", "Norwegian krone", "Polish zloty", "Czech koruna"];
const STORE_NUMBER = { pattern: "\\d{3}", pattern_help: "A store number has 3 digits, such as 118." };

const TYPICAL: Param[] = [
  { name: "week", label: "Week", type: "date", required: true, description: "Any day of the week to report on." },
  { name: "region", label: "Region", type: "enum", values: ["All regions", ...STORES], default: "All regions", description: "The report has only the stores of this region." },
  { name: "returns", label: "Take off returns", type: "bool", default: true },
  { name: "stores", label: "Only these stores", type: "list", items: "string", description: "Store numbers. Leave it empty for all stores.", ...STORE_NUMBER },
];

const EVERY: Param[] = [
  { name: "order", label: "Order number", type: "string", required: true, description: "The order to report on.", pattern: "ORD-\\d{5}", pattern_help: "An order number is ORD- and 5 digits, such as ORD-48210." },
  { name: "note", label: "Text for the first page", type: "string" },
  { name: "days", label: "Days to look back", type: "int", min: 1, max: 90, default: 30 },
  { name: "discount", label: "Smallest discount", type: "float", min: 0, max: 75 },
  { name: "closed", label: "Include closed stores", type: "bool", description: "Stores that closed during these days." },
  { name: "region", label: "Region", type: "enum", values: ["All regions", ...STORES], default: "All regions" },
  { name: "currency", label: "Currency", type: "enum", values: CURRENCIES, default: "US dollar" },
  { name: "connection", label: "Data from", type: "connection", required: true, description: "The connection to read the sales from." },
  { name: "day", label: "Day", type: "date", required: true, min: "2021-01-01", max: "2031-12-31" },
  { name: "span", label: "Compare with", type: "date_range", required: true, description: "Sales of these days stand beside the report." },
  { name: "stores", label: "Only these stores", type: "list", items: "string", max_items: 1000, ...STORE_NUMBER },
  { name: "limits", label: "Limits for a warning", type: "list", items: "int", min: 1, max: 100, max_items: 5 },
  { name: "kinds", label: "Kinds of store", type: "list", items: "enum", values: ["Large", "Small", "Outlet", "Seasonal"] },
  { name: "tenant", label: "Tenant", type: "string", bind: "caller.tenant" },
];

/** Known only for a person who signed in, so no schedule can start it. */
const PERSONAL: Param[] = [{ name: "tenant", label: "Tenant", type: "string", required: true, bind: "caller.tenant" }];

const GROUPS = ["Time", "Stores", "Money", "Layout", "Sending"];
const MANY: Param[] = Array.from({ length: 32 }, (_, i): Param => {
  const kind = (["date", "enum", "int", "bool", "string", "enum"] as const)[i % 6]!;
  const label = `${["First week", "Region", "Smallest amount", "Show returns", "Title of the page", "Currency"][i % 6]}${i < 6 ? "" : ` ${i + 1}`}`;
  const usual = { date: "2026-12-21", enum: i % 6 === 1 ? "North" : "US dollar", int: 500, bool: true, string: "Sales by store" }[kind];
  return { name: `value_${i + 1}`, label, type: kind, order: i, group: GROUPS[Math.min(4, Math.floor(i / 6.5))], ...(kind === "enum" && { values: i % 6 === 1 ? STORES : CURRENCIES }), ...(kind === "int" && { min: 0, max: 100_000 }), ...(i === 0 || i === 7 ? { required: true } : { default: usual }) };
});

const LONG = "The name that the person who wrote this automation gave to one of its values, and that nobody made shorter in many years";
const LONGEST: Param[] = Array.from({ length: 5 }, (_, i): Param => ({ name: `a_value_with_a_long_name_${i}`, label: `${LONG} ${i + 1}`, description: `${LONG}. `.repeat(3), type: (["date", "string", "int", "enum", "list"] as const)[i]!, items: "string", values: [LONG, ...STORES], required: i < 2 }));

/** By the id of the automation. The others need nothing. */
export const ASKS: Record<string, Param[]> = { "script-001": TYPICAL, "au-late": EVERY, "script-002": MANY, "au-longest": LONGEST, "au-questions": PERSONAL, "au-returns": TYPICAL.slice(1, 3) };
export const asksOf = (id: string): Param[] => ASKS[id] ?? [];

export const USED: Record<string, Record<string, unknown[]>> = { "au-late": { order: ["ORD-48210", "ORD-48177", "ORD-47902"] }, "script-001": { region: ["North", "South"] } };

export const CONNECTIONS = [
  { name: "warehouse", kind: "trino", description: "Sales and stock of all stores" },
  { name: "warehouse-archive", kind: "trino", description: "Sales before 2021" },
  { name: "finance", kind: "trino", description: "Accounts and invoices" },
];

/** What a run was given, where it is not kept with the run. */
const GIVEN: Record<string, Record<string, unknown>> = {
  "script-001": { week: "2026-12-14", region: "North", returns: true },
  "au-late": { order: "48210", days: 30, closed: true, region: "All regions", currency: "Euro", connection: "warehouse", day: "2026-12-14", span: { from: "2026-12-07", to: "2026-12-13" }, stores: ["118", "204"] },
};
export const givenOf = (automation: string): Record<string, unknown> => GIVEN[automation] ?? {};
