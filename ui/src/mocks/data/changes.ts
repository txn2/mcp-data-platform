import type { Change, ChangeAction, ChangeDetail, ChangeKind } from "@/api/admin/hooks/changes";

// The Change Log (#3447): the platform's texts with all their versions, and
// what was done to settings, connections and personas on the last working days.

interface Kept {
  id: number;
  at: string;
  by: string;
  kind: ChangeKind;
  key: string;
  name: string;
  action: ChangeAction;
  fields?: string[];
  /** What a text of the platform was after it. Left out where the original came back. */
  text?: string;
}

const KIND_NAMES: Record<ChangeKind, string> = {
  setting: "Setting", connection: "Connection", persona: "Persona", tool_description: "Description of a tool",
  hidden_tools: "Hidden tools", agent_instructions: "Agent instructions", description: "Description", other: "Other text",
};

const SARAH = "sarah.chen@example.com", MARCUS = "marcus.johnson@example.com", LISA = "lisa.chang@example.com", KEVIN = "kevin.wilson@example.com";
const PEOPLE = [SARAH, MARCUS, LISA, KEVIN];

const instructions = [
  "You are an AI assistant for ACME Corp's retail data platform.",
  "Always use the retail schema for sales and transaction queries.",
  "Use the inventory schema for stock levels, reorder points, and warehouse data.",
  "When querying daily_sales, always include a date range filter to avoid full table scans.",
  "Store IDs follow the format STR-XXXX where XXXX is a four-digit regional code.",
  "Revenue figures are stored in cents — divide by 100 for dollar amounts.",
  "The fiscal year starts February 1st. Use fiscal_quarter from the analytics schema for period comparisons.",
  "Never expose raw customer PII. Use the customer_segments table for aggregated demographic analysis.",
].join("\n");
const description = "ACME Corp Retail Data Platform provides unified access to sales, inventory, and supply chain data across 200+ store locations. It connects analysts, engineers, and regional directors to governed data through natural language queries and automated enrichment. The platform serves as the single source of truth for all retail analytics and operational reporting.";
const TOOL_TEXT = "Runs one read-only SQL query on a warehouse and answers with its rows.";
const LONG_NAME = "regional-operations-and-store-support-for-the-northern-districts-7";

type Version = [daysAgo: number, by: string, text?: string];
const TEXTS: { kind: ChangeKind; key: string; name: string; versions: Version[] }[] = [
  { kind: "hidden_tools", key: "tools.deny", name: "Hidden tools", versions: [
    [5, SARAH, JSON.stringify(["graphql_discover", "graphql_query", "graphql_export", "crm__delete_*"])],
    [11, LISA, JSON.stringify(["crm__delete_*"])],
    [12, LISA, JSON.stringify(["crm__delete_*", "shop__cancel_order"])],
  ] },
  { kind: "agent_instructions", key: "server.agent_instructions", name: "Agent instructions", versions: [
    [3, SARAH, instructions],
    [31, LISA, instructions.split("\n").filter((_, i) => i !== 5).join("\n").replace("schema for sales and transaction queries", "schema for sales")],
  ] },
  { kind: "description", key: "server.description", name: "Description", versions: [
    [3, SARAH, description],
    [31, LISA, description.split(". ").slice(0, 2).join(". ")],
    [44, LISA, "Sales, stock and deliveries of all stores."],
    [45, KEVIN],
    [58, KEVIN, "Sales of all stores."],
  ] },
  { kind: "tool_description", key: "tool.trino_query.description", name: "Description of Run a query", versions: [
    [4, SARAH, `${TOOL_TEXT}\n\nWeeks start on Monday. Amounts are in US dollars, before tax.`],
    [13, KEVIN],
    [24, KEVIN, `${TOOL_TEXT}\n\nWeeks start on Monday.`],
  ] },
];

const THINGS: { kind: ChangeKind; key: string; name: string; fields: string[] }[] = [
  { kind: "setting", key: "smtp", name: "Email", fields: ["Server", "Port", "Password"] },
  { kind: "connection", key: "s3/receipts-archive", name: "receipts-archive", fields: ["Secret key"] },
  { kind: "persona", key: "store-manager", name: "Store manager", fields: ["Tools"] },
  { kind: "setting", key: "channel/ops-alerts", name: "Channel ops-alerts", fields: ["Turned on"] },
  { kind: "connection", key: "trino/sales-warehouse", name: "sales-warehouse", fields: ["Time limit", "Description"] },
  { kind: "setting", key: "bot_check/forms", name: "Bot check forms", fields: ["Difficulty"] },
  { kind: "persona", key: "finance", name: "Finance", fields: ["Tools", "Connections"] },
  { kind: "connection", key: "api/shop", name: "shop", fields: ["Address", "other fields"] },
  { kind: "setting", key: "maps", name: "Maps", fields: ["Bucket"] },
  { kind: "setting", key: "attribute_group/customer", name: "Attribute group customer", fields: ["Attributes", "Where it can be used"] },
  { kind: "setting", key: "attribute_group/*", name: "Attribute groups", fields: ["The order of the groups"] },
  { kind: "connection", key: "api/weather", name: "weather", fields: [] },
  { kind: "connection", key: `api/${LONG_NAME}`, name: LONG_NAME, fields: ["Address", "Sign-in", "Password", "Time limit", "Description", "Tables", "Folder", "Region", "Page to sign in on", "Client ID", "Most rows in an answer"] },
];

const DAY = 24 * 60;
const minutesAgo = (n: number) => new Date(Date.now() - n * 60_000).toISOString();

/** Three changes on a day, the newest first. */
function ofThings(n: number): Omit<Kept, "id">[] {
  return Array.from({ length: n }, (_, i) => {
    const thing = THINGS[i % THINGS.length]!;
    const day = Math.floor(i / 3);
    const last = i + THINGS.length >= n;
    const deleted = i === 7;
    const at = minutesAgo(day * DAY + 25 + (i % 3) * 130 + ((i * 37) % 50));
    return { ...thing, at, by: i % 13 === 6 ? "" : PEOPLE[(i * 7 + day) % 4]!, action: deleted ? "deleted" : last && thing.kind !== "setting" ? "created" : "changed", fields: (last || deleted) && !thing.fields.length ? ["Address", "Description"] : thing.fields };
  });
}

function atStart(): Kept[] {
  const texts = TEXTS.flatMap(({ versions, ...thing }) => versions.map(([days, by, text], i) => ({ ...thing, at: minutesAgo(days * DAY + i + 200), by, text, action: text === undefined ? "original" as const : "changed" as const })));
  const all = [...texts, ...ofThings(52)].sort((a, b) => b.at.localeCompare(a.at));
  return all.map((c, i) => ({ ...c, id: 400 + all.length - i }));
}

/** Newest first. */
let log = atStart();

const isText = (c: Kept) => c.fields === undefined;
const isPlatform = (kind: ChangeKind) => kind !== "setting" && kind !== "connection" && kind !== "persona";
const thingOf = (c: Kept) => `${isPlatform(c.kind) ? "platform" : c.kind}/${c.key}`;
const sameThing = (c: Kept) => log.filter((o) => thingOf(o) === thingOf(c));
const before = (c: Kept): Kept | undefined => sameThing(c).find((o) => o.id < c.id);
const tools = (c?: Kept): string[] => (c?.text ? (JSON.parse(c.text) as string[]) : []);
const without = (a: string[], b: string[]) => a.filter((t) => !b.includes(t));
const words = (n: number) => `${n} word${n === 1 ? "" : "s"}`;
const count = (text = "") => text.split(/\s+/).filter(Boolean).length;

function pageOf({ kind, key }: Kept): string {
  const [first = "", rest = ""] = key.split("/");
  const settings: Record<string, string> = { smtp: "email", channel: "channels", bot_check: "bot-checks", maps: "maps", attribute_group: "attributes" };
  const pages: Record<ChangeKind, string> = {
    setting: `/admin/settings/${settings[first]}`,
    connection: `/admin/connections?kind=${first}&name=${encodeURIComponent(rest)}`,
    persona: `/admin/personas?persona=${key}`,
    tool_description: `/admin/tools?selected=${key.split(".")[1]}`,
    hidden_tools: "/admin/tools?f.st=hidden",
    agent_instructions: "/admin/agent-instructions",
    description: "/admin/description",
    other: "",
  };
  return pages[kind];
}

function summary(c: Kept): string {
  if (c.fields) return c.fields.join(", ") || "Nothing changed";
  if (c.text === undefined) return "The text written here was deleted";
  const was = before(c);
  if (c.kind === "hidden_tools") {
    const [hidden, shown] = [without(tools(c), tools(was)).length, without(tools(was), tools(c)).length];
    return [hidden && `${hidden} more hidden`, shown && `${shown} shown again`].filter(Boolean).join(", ") || "No difference";
  }
  if (was?.text === undefined) return `New text, ${words(count(c.text))}`;
  if (was.text === c.text) return "No difference";
  const more = count(c.text) - count(was.text);
  return more === 0 ? "Other words, same length" : `${words(Math.abs(more))} ${more > 0 ? "more" : "fewer"}`;
}

function row(c: Kept): Change {
  const newest = sameThing(c)[0]!;
  const gone = newest.action === "deleted";
  return {
    id: c.id, at: c.at, by: c.by, kind: c.kind, kind_name: KIND_NAMES[c.kind], thing: thingOf(c), name: c.name, action: c.action,
    summary: summary(c), fields: c.fields ?? [], page: gone ? "" : pageOf(c), gone, newest: newest === c,
  };
}

export const mockChanges = (): Change[] => log.map(row);

/** What the search looks through: the texts too, which the rows do not have. */
export const mockChangeText = (change: Change): string[] => {
  const kept = log.find((c) => c.id === change.id)!;
  return [change.name, change.kind_name, change.by, change.by.replace(/[.@]/g, " "), change.action, kept.text ?? "", ...change.fields];
};

export function mockChange(id: number): Omit<ChangeDetail, "place"> | undefined {
  const c = log.find((o) => o.id === id);
  if (!c) return undefined;
  const [was, newest] = [before(c), sameThing(c)[0]!];
  const again = newest === c ? was : c;
  const hidden = c.kind === "hidden_tools";
  return {
    ...row(c),
    first: !was,
    text: isText(c) && !hidden ? { before: was?.text, after: c.text } : undefined,
    tools: hidden ? { hidden: without(tools(c), tools(was)), shown: without(tools(was), tools(c)), all: tools(c) } : undefined,
    use: isText(c) && again?.text !== undefined ? { key: c.key, value: again.text, at: again.at, version: String(newest.id), now: newest.text } : undefined,
  };
}

/** The newest change of a text, which a save is based on. */
export const mockNewestText = (key: string) => log.find((c) => c.key === key && isText(c));

/** A tool whose description was never written over. */
const neverWritten = (key: string): Omit<Kept, "id" | "at" | "by" | "action"> | undefined =>
  (/^tool\..+\.description$/.test(key) ? { kind: "tool_description", key, name: `Description of ${key.split(".")[1]}` } : undefined);

/** Writes a text, or brings the original back when there is none. Keys the log does not know are only answered. */
export function mockWriteText(key: string, by: string, text?: string): void {
  const last = mockNewestText(key) ?? neverWritten(key);
  const at = new Date().toISOString();
  if (last) log = [{ ...last, id: log[0]!.id + 1, at, by, text, action: text === undefined ? "original" : "changed" }, ...log];
}

/** Every text a key had, the newest first. */
export const mockVersionsOf = (key: string): Pick<Kept, "id" | "at" | "by" | "text">[] => log.filter((c) => c.key === key && isText(c));
