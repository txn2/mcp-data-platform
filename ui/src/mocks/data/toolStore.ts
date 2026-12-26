import type { RunAsLimits, ToolAccess, ToolPage, ToolRow } from "@/api/admin/hooks/tools";
import type { ToolEffect } from "@/api/admin/hooks/enrichmentRules";
import { formatToolName } from "@/lib/formatToolName";
import { mockNewestText } from "./changes";
import { mockEvents } from "./events";
import { mockPersonaDetails } from "./personas";

// The tools of the mock platform (#3441 to #3444). Which are hidden and what
// somebody wrote over a description come from the Change Log's texts, and the
// numbers from the recorded events, so that every page says the same.

const KIND_NAMES: Record<string, string> = {
  search: "Search", trino: "Databases", s3: "File storage", knowledge: "Knowledge", portal: "Assets and files", api: "APIs", graphql: "GraphQL", postgres: "Databases of applications", platform: "Platform", mcp: "Connected servers",
};
export const TOOL_KINDS = Object.keys(KIND_NAMES);

const LONG = "regional-operations-and-store-support-for-the-northern-districts";
/** Kinds whose connection is chosen with each call. */
export const CHOICES: Record<string, string[]> = {
  trino: ["acme-warehouse", "acme-staging"], s3: ["acme-data-lake", "acme-reports"], api: ["acme-billing-api", "acme-ledger-api"], graphql: ["acme-orders-graph"], postgres: [],
};

type Schema = Record<string, unknown>;
const text = (description: string, more: Schema = {}): Schema => ({ type: "string", description, ...more });
const object = (properties: Record<string, Schema>, ...required: string[]): Schema => ({ type: "object", properties, required });

const CONNECTION = text("The database to use. Left out, the default one is used.");
const SQL = text("The SQL query. One statement, which only reads.", { minLength: 1 });
const ID = text("The id of the item.");

const QUERY = object({
  sql: SQL, connection: CONNECTION,
  limit: { type: "integer", description: "The most rows to return.", default: 1000, minimum: 1, maximum: 10000 },
  timeout_seconds: { type: "integer", description: "When to stop the query.", default: 120, minimum: 1, maximum: 300 },
  format: { type: "string", description: "How the rows are written.", enum: ["json", "csv", "markdown"], default: "json" },
}, "sql");
const TABLE = object({ connection: CONNECTION, catalog: text("The catalog of the table."), schema: text("The schema of the table."), table: text("The name of the table."), include_sample: { type: "boolean", description: "Add five rows of the table.", default: false } }, "catalog", "schema", "table");
const FILE = object({
  action: { type: "string", description: "What to do with the file.", enum: ["get", "put", "copy", "delete"] },
  connection: text("Where the file is."), bucket: text("The bucket."), key: text("The path of the file.", { maxLength: 1024 }), content: text("What to write, for put."), target_key: text("The new path, for copy."),
}, "action", "bucket", "key");
const EVENT = object({
  title: text("The title of the event."),
  start: text("When it starts.", { format: "date-time" }),
  minutes: { type: "integer", description: "How long it takes.", minimum: 5, maximum: 1440, default: 60 },
  attendees: { type: "array", description: "Who is invited.", items: object({ name: text("The full name."), email: text("The address the invitation goes to.", { format: "email" }), optional: { type: "boolean", description: "Whether it goes on without this person." } }, "email") },
  room: { type: "object", description: "Where it takes place.", properties: { building: text("The building."), number: text("The number on the door."), equipment: { type: "array", description: "What has to be there.", items: { type: "string", enum: ["screen", "camera", "whiteboard"] } } }, required: ["building"] },
  tags: { type: "array", description: "Words to find it by.", items: { type: "string" } },
  notes: text("Anything else."), color: text("The color in the calendar.", { enum: ["green", "blue", "orange"] }), private: { type: "boolean", description: "Only the invited people see the title." },
  repeat: { type: "integer", description: "How many times it takes place.", default: 1, minimum: 1 }, reminder_minutes: { type: "integer", description: "When to remind the people." }, zone: text("The time zone.", { default: "America/Chicago" }), calendar_id: text("The calendar."),
}, "title", "start");

type Made = [name: string, title: string, kind: string, effect: ToolEffect, description: string, args?: Schema, connection?: string];

const PORTAL_TOOLS: [string, string, ToolEffect][] = [
  ["manage_asset", "Work with assets", "changes"], ["manage_resource", "Work with resources", "changes"], ["manage_prompt", "Work with prompts", "changes"], ["manage_project", "Work with projects", "changes"], ["manage_feedback", "Work with feedback", "changes"],
  ["manage_approval", "Work with approvals", "changes"], ["notify", "Send a message", "adds"], ["manage_application", "Work with applications", "changes"], ["manage_site", "Work with sites", "changes"], ["manage_schema", "Work with the tables of an application", "changes"],
];

const MADE: Made[] = [
  ["search", "Search", "search", "reads", "Finds tables, knowledge, assets and everything else the platform knows.\n\nUse it before any query, so that the right table and the meaning of its columns are known.", object({ intent: text("What you want to know, in one sentence."), limit: { type: "integer", description: "The most results.", default: 10, minimum: 1, maximum: 50 }, providers: { type: "array", description: "Only these sources.", items: { type: "string", enum: ["catalog", "knowledge", "assets", "memory"] } } }, "intent")],
  ["fetch", "Fetch", "search", "reads", "Reads one thing that search found, whole.", object({ reference: text("The reference that search gave.") }, "reference")],
  ["trino_query", "Run a query", "trino", "reads", "Runs one read-only SQL query on a warehouse and answers with its rows.", QUERY],
  ["trino_execute", "Change data", "trino", "changes", "Runs one SQL statement that changes data. The person has to agree first.", object({ sql: text("The SQL statement. It may change data.", { minLength: 1 }), connection: CONNECTION }, "sql")],
  ["trino_browse", "Browse the warehouse", "trino", "reads", "Lists catalogs, schemas or tables.", object({ connection: CONNECTION, catalog: text("Only this catalog."), schema: text("Only this schema."), pattern: text("Only names that fit, as in SQL LIKE.") })],
  ["trino_describe_table", "Describe a table", "trino", "reads", "Shows the columns of a table with what the catalog says about them.", TABLE],
  ["trino_export", "Export a query", "trino", "adds", "Runs a query and saves all its rows as a file.", object({ sql: SQL, connection: CONNECTION, name: text("The name of the file."), format: { type: "string", enum: ["csv", "xlsx", "parquet"], description: "The kind of file.", default: "csv" } }, "sql", "name")],
  ["s3_list", "List files", "s3", "reads", "Lists buckets, or the files of one.", object({ connection: text("Where to look."), bucket: text("The bucket. Left out, the buckets are listed."), prefix: text("Only paths that begin with this.") })],
  ["s3_object", "Read or write a file", "s3", "changes", "Reads, writes, copies or deletes one file.", FILE],
  ["api_discover", "Look up an API", "api", "reads", "Shows the operations of a connected API.", object({ connection: text("The API."), query: text("What the operation should do.") }, "connection")],
  ["api_invoke_endpoint", "Call an API", "api", "changes", "Calls one operation of a connected API.", object({ connection: text("The API."), operation_id: text("The operation, as api_discover gives it."), parameters: { type: "object", description: "The values of the operation." }, body: { description: "What is sent." } }, "connection", "operation_id")],
  ["api_export", "Export from an API", "api", "adds", "Calls an operation and saves the answer as a file.", object({ connection: text("The API."), operation_id: text("The operation."), name: text("The name of the file.") }, "connection", "operation_id", "name")],
  ["graphql_discover", "Look up a GraphQL API", "graphql", "reads", "Shows the types and fields of a GraphQL API.", object({ connection: text("The API."), type: text("Only this type.") })],
  ["graphql_query", "Query a GraphQL API", "graphql", "changes", "Sends a query or a mutation.", object({ connection: text("The API."), query: text("The GraphQL document."), variables: { type: "object", description: "The variables of the document." } }, "query")],
  ["graphql_export", "Export from a GraphQL API", "graphql", "adds", "Sends a query and saves the answer as a file.", object({ query: text("The GraphQL document."), name: text("The name of the file.") }, "query", "name")],
  ["app_db_query", "Query an application’s database", "postgres", "reads", "Reads the tables of an application.", object({ connection: text("The database."), sql: SQL }, "sql")],
  ["app_db_execute", "Change an application’s data", "postgres", "changes", "Changes the tables of an application.", object({ connection: text("The database."), sql: text("The SQL statement.") }, "sql")],
  ["memory_capture", "Remember something", "knowledge", "adds", "Keeps something a person said, so that it is known in the next conversation.", object({ content: text("What to remember."), category: text("What it is about.", { enum: ["preference", "correction", "fact"] }) }, "content")],
  ["memory_manage", "Work with memories", "knowledge", "changes", "Lists, changes and forgets what was remembered.", object({ command: text("What to do.", { enum: ["list", "update", "forget"] }), id: ID }, "command")],
  ["apply_knowledge", "Review knowledge", "knowledge", "changes", "Writes a reviewed insight into the catalog or a knowledge page.", object({ insight_id: ID, target: text("Where it goes.", { enum: ["catalog", "page"] }) }, "insight_id")],
  ["save_asset", "Save an asset", "portal", "adds", "Saves a chart, a page or a file in the portal.", object({ name: text("The name of the asset."), content: text("What is in it."), kind: text("The kind of asset.", { enum: ["html", "markdown", "csv", "svg"] }) }, "name", "content")],
  ...PORTAL_TOOLS.map(([name, title, effect]): Made => [name, title, "portal", effect, `${title}: lists them, reads one, and changes what the person may change.`, object({ action: text("What to do.", { enum: ["list", "get", "create", "update", "delete"] }), id: ID }, "action")]),
  ["platform_info", "About the platform", "platform", "reads", "Tells what this platform is, how to work with it, and what is connected."],
  ["list_connections", "List the connections", "platform", "reads", "Lists the connections the person may use."],
  ["run_script", "Run an automation", "platform", "changes", "Runs an automation and answers with its output.", object({ name: text("The automation."), params: { type: "object", description: "Its values." } }, "name")],
  ["manage_script", "Work with automations", "platform", "changes", "Lists, writes, publishes and deletes automations.", object({ command: text("What to do.", { enum: ["list", "get", "save", "run", "delete"] }), name: text("The automation.") }, "command")],
  ["manage_table", "Register a table", "platform", "changes", "Tells the catalog about a table.", object({ action: text("What to do.", { enum: ["register", "remove"] }), table: text("The table, as catalog.schema.table.") }, "action", "table")],
  ["crm_search_accounts", "Search accounts", "mcp", "unstated", "Searches CRM accounts by name, industry or region.", object({ query: text("Words of the name or the address."), industry: text("Only this industry."), limit: { type: "integer", description: "The most accounts.", default: 25 } }, "query"), "acme-crm-gateway"],
  ["crm_get_account", "Get an account", "mcp", "unstated", "", object({ account_id: ID }, "account_id"), "acme-crm-gateway"],
  ["crm_list_opportunities", "List opportunities", "mcp", "unstated", "Lists the sales opportunities of an account.", object({ account_id: ID, stage: text("Only this stage.", { enum: ["prospecting", "qualification", "proposal", "closed_won", "closed_lost"] }) }, "account_id"), "acme-crm-gateway"],
  ["crm__delete_note", "Delete a note", "mcp", "changes", "Deletes a note.", object({ note: ID }, "note"), "crm"],
  ["crm__delete_account", "Delete an account", "mcp", "changes", "Deletes an account with everything in it.", object({ account: ID }, "account"), "crm"],
  ["crm__add_note", "Add a note", "mcp", "adds", "Adds a note to an account.", object({ account: ID, text: text("The note.") }, "account", "text"), "crm"],
  ["shop__list_orders", "List orders", "mcp", "reads", "Lists the orders of the shop.", object({ day: text("Only this day.", { format: "date" }) }), "shop"],
  ["shop__cancel_order", "Cancel an order", "mcp", "changes", "Cancels an order and pays it back.", object({ order: ID }, "order"), "shop"],
  ["calendar__list_events", "List events", "mcp", "reads", "Lists the events of a calendar between two days.", object({ calendar_id: ID, from: text("The first day.", { format: "date" }), to: text("The last day.", { format: "date" }) }, "from", "to"), "calendar"],
  ["calendar__get_event", "Get an event", "mcp", "reads", "Reads one event.", object({ event_id: ID }, "event_id"), "calendar"],
  ["calendar__create_event", "Create an event", "mcp", "adds", "Adds an event to a calendar and invites the people.", EVENT, "calendar"],
  ["calendar__delete_event", "Delete an event", "mcp", "changes", "Deletes an event.", object({ event_id: ID }, "event_id"), "calendar"],
  ["calendar__list_calendars", "List calendars", "mcp", "reads", "Lists the calendars.", undefined, "calendar"],
  ["calendar__find_free_time", "Find a free time", "mcp", "reads", "Finds a time when everybody is free.", object({ people: { type: "array", description: "The addresses of the people.", items: { type: "string", format: "email" } } }, "people"), "calendar"],
  ["calendar__invite", "Invite a person", "mcp", "unstated", "Invites a person to an event.", object({ event_id: ID, email: text("The address of the person.", { format: "email" }) }, "event_id", "email"), "calendar"],
  ...Array.from({ length: 12 }, (_, i): Made => [`support__report_${i + 1}`, `Report ${i + 1} of the store support`, "mcp", "reads", `Reads report ${i + 1}, one of the numbered reports of the store support.`, object({ month: text("The month, as 2026-12.") }), "support"]),
  [`${LONG}__create_replacement_delivery_request`, "Create a request for a replacement delivery to one of the stores of the northern districts", "mcp", "unstated", "Creates a request.", object({ store: ID }, "store"), LONG],
];

const DAY = 86_400_000;
const PERSONA_PEOPLE: Record<string, number> = { admin: 2, "data-engineer": 6, "inventory-analyst": 14, "regional-director": 5, "finance-executive": 3, "store-manager": 48 };

/** "crm__*" as a pattern. */
const fits = (rule: string, name: string) => new RegExp(`^${rule.replace(/[.+^${}()|[\]\\]/g, "\\$&").replace(/\*/g, ".*")}$`).test(name);
export const mockHidingRules = (): string[] => JSON.parse(mockNewestText("tools.deny")?.text ?? "[]") as string[];

/** Without a database the configuration file says which tools are shown. */
const FILE_HIDES = /^(shop__|support__)/;
function hiddenBy(name: string, fromFile: boolean): ToolRow["hidden"] {
  if (fromFile) return FILE_HIDES.test(name) ? { why: "file" } : undefined;
  const rule = mockHidingRules().find((r) => fits(r, name));
  if (!rule) return undefined;
  return rule === name ? { why: "name" } : { why: "rule", rule };
}

function accessOf(name: string, connection?: string): ToolAccess[] {
  return Object.values(mockPersonaDetails).map((p) => {
    const forbids = p.deny_tools.find((r) => fits(r, name));
    const allows = p.allow_tools.find((r) => fits(r, name));
    const no_connection = !forbids && Boolean(allows) && p.name !== "admin" && connection === "crm";
    return { persona: p.name, name: p.display_name, may: !forbids && Boolean(allows) && !no_connection, rule: forbids ?? allows, forbidden: Boolean(forbids), no_connection, people: PERSONA_PEOPLE[p.name] };
  });
}

function rowOf([name, title, kind, effect, original, , connection = ""]: Made, fromFile: boolean): ToolRow {
  const calls = fromFile ? [] : mockEvents().filter((e) => e.tool === name && Date.parse(e.at) > Date.now() - DAY);
  const failed = calls.filter((e) => e.result === "failed").length;
  const own = mockNewestText(`tool.${name}.description`);
  return {
    name, title, kind, kind_name: KIND_NAMES[kind] ?? kind, effect, connection, connection_chosen: kind in CHOICES,
    description: own?.text ?? original, changed: own?.text === undefined ? undefined : { by: own.by, at: own.at },
    calls: calls.length, failed, held: calls.filter((e) => e.result === "waited").length, fails_often: failed >= 5 && failed * 10 >= calls.length,
    personas: accessOf(name, connection).filter((a) => a.may).length, hidden: hiddenBy(name, fromFile),
  };
}

export const mockToolRows = (fromFile: boolean): ToolRow[] => MADE.map((m) => rowOf(m, fromFile));
export const mockToolTitle = (name: string) => MADE.find((m) => m[0] === name)?.[1];
/** What a person reads for a tool, one that is gone included. */
export const mockTitleOf = (name: string) => formatToolName(name, mockToolTitle(name));
export const mayUse = (name: string) => accessOf(name, MADE.find((m) => m[0] === name)?.[6]).filter((a) => a.may).map((a) => a.persona);

const OWNERS = "Automations run with the rights of the person who owns them, so “Run as” cannot show what a persona would get. Choose your own access.";
const RUN_AS: Record<string, RunAsLimits> = {
  run_script: { never: true, refused: [], why: OWNERS },
  manage_script: { never: false, argument: "command", refused: ["delete", "run", "save"], why: OWNERS },
};
export const mockRunAs = (name: string): RunAsLimits => RUN_AS[name] ?? { never: false, refused: [] };

export function mockToolPage(name: string, fromFile: boolean): ToolPage | undefined {
  const made = MADE.find((m) => m[0] === name);
  if (!made) return undefined;
  const row = rowOf(made, fromFile);
  const rule = row.hidden?.rule;
  const key = `tool.${name}.description`;
  return {
    ...row,
    original: made[4], original_from: name === "notify" ? "file" : "tool", text_key: key, text_version: String(mockNewestText(key)?.id ?? 0),
    arguments: made[5] ?? { type: "object", properties: {} }, added: name === "platform_info" ? [] : ["session_id", "purpose"],
    access: accessOf(name, row.connection),
    also_hidden: rule ? MADE.filter((m) => m[0] !== name && fits(rule, m[0])).map((m) => ({ name: m[0], title: m[1] })) : [],
    connections: CHOICES[row.kind] ?? [], counted: !fromFile, read_only: fromFile, run_as: mockRunAs(name),
  };
}
