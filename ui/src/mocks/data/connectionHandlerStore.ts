import type { AutomationChoice, CallHandlerKind, ConnectionHandler, HandlerFailure, RecentCall } from "@/api/admin/hooks/connectionHandlers";
import { ago } from "./connectionStore";

// The policies, transforms and watches on the connections of the mock portal
// (#3463), and the calls that can be tried on them (#3464).

export const ME = "sarah.chen@example.com";
const LISA = "lisa.chang@example.com";
const DAVID = "david.park@example.com";

const LIMIT = { name: "limit", type: "float", label: "Limit in dollars", description: "A refund over this amount needs an approval.", required: true, default: 500 };
const DIGITS = { name: "digits", type: "int", label: "Digits that stay", description: "How many digits at the end people still see.", required: true, min: 0, max: 10 };
const CHANNEL = { name: "channel", type: "string", label: "Channel", description: "Where the message is sent.", required: true };
const STORES = { name: "stores", type: "list", label: "Stores", description: "Only for these stores.", required: false };
const TONE = { name: "tone", type: "string", label: "Tone", required: false, values: ["short", "friendly"], default: "short" };

type Choice = AutomationChoice & { kinds: CallHandlerKind[] };
const automation = (id: string, display_name: string, description: string, kinds: CallHandlerKind[], more: Partial<AutomationChoice> = {}): Choice => ({
  id, name: display_name.toLowerCase().replace(/ /g, "-"), display_name, description, owner_email: LISA, projects: [], version: 3, running_version: 3, running_defines: true, parameters: [], full: false, kinds, ...more,
});

export const mockAutomationChoices: Choice[] = [
  automation("conh-refunds", "Check refunds", "Refunds over a limit need an approval", ["policy"], { projects: ["Customer service"], parameters: [LIMIT] }),
  automation("conh-night", "No deletions at night", "Refuses deletions between 8 PM and 6 AM", ["policy"], { owner_email: DAVID, version: 4 }),
  automation("conh-count", "Limit the number of refunds", "At most 20 refunds a day for each person", ["policy"], { version: 1, running_version: 0, running_defines: false, parameters: [STORES] }),
  automation("conh-ask", "Ask before changes", "Every change of data needs an approval", ["policy"], { version: 2, running_version: 2, full: true }),
  automation("conh-phone", "Hide phone numbers", "Shows only the last digits", ["transform"], { version: 5, running_version: 5, projects: ["Customer service"], parameters: [DIGITS] }),
  automation("conh-store", "Add the store name", "Adds the name to the number of a store", ["transform"], { version: 2, running_version: 2, owner_email: DAVID }),
  automation("conh-tell", "Tell the team about refunds", "Sends a message", ["watch"], { version: 6, running_version: 6, parameters: [CHANNEL, TONE] }),
  automation("conh-copy", "Copy new orders", "Writes new orders to the warehouse", ["watch"]),
  automation("conh-weekly", "Weekly sales by store", "Adds up the sales of the week", [], { projects: ["Weekly reporting"] }),
];

const STARTED = new Map(mockAutomationChoices.map((a) => [a.id, a.version]));
const automationOf = (id: string) => mockAutomationChoices.find((a) => a.id === id)!;

type Given = Partial<ConnectionHandler> & Pick<ConnectionHandler, "handler" | "kind" | "script_id" | "connection">;
const NO_CALLS = { matched: 0, denied: 0, held: 0, errors: 0, queued: 0, p50_ms: 0, p99_ms: 0 };

function made({ script_id, kind, ...given }: Given): ConnectionHandler {
  const { parameters: _parameters, kinds: _kinds, projects: _projects, full: _full, running_defines: _defines, ...a } = automationOf(script_id);
  return {
    type: kind, name: a.name, kind, script_id, automation: { ...a },
    operations: [], personas: [], users: [], conditions: [], args: {}, timeout_ms: 2000, on_failure: { policy: "hold", transform: "fail", watch: "" }[kind],
    items_path: "", writes: {}, protected: [], order: 0, plan: false, plan_margin: 0, enabled: true, contract: "", version: "1",
    created_by: ME, created_at: ago(30_000), running_version: a.running_version, approved_by: LISA, waiting_version: 0, cannot_run: "", stats: NO_CALLS,
    ...given,
  };
}

const START = (): ConnectionHandler[] => [
  made({ handler: "conh-1", kind: "policy", script_id: "conh-refunds", connection: "shop", operations: ["accept_return"], args: { limit: 500 }, stats: { matched: 12, denied: 1, held: 3, errors: 2, queued: 0, p50_ms: 14, p99_ms: 120 } }),
  made({ handler: "conh-2", kind: "policy", script_id: "conh-night", connection: "shop", operations: ["delete_customer"], on_failure: "deny", running_version: 3, waiting_version: 4, stats: { matched: 2, denied: 1, held: 0, errors: 0, queued: 0, p50_ms: 6, p99_ms: 9 } }),
  made({ handler: "conh-3", kind: "transform", script_id: "conh-phone", connection: "shop*", operations: ["get_customer", "list_customers", "get_order", "POST /customers/*"], personas: ["analyst"], users: [DAVID], protected: ["body.customer.mail"], args: { digits: 4 }, order: 1, stats: { matched: 1174, denied: 0, held: 0, errors: 0, queued: 0, p50_ms: 11, p99_ms: 48 } }),
  made({ handler: "conh-4", kind: "transform", script_id: "conh-store", connection: "shop", operations: ["get_order"], on_failure: "original", order: 2, stats: { matched: 168, denied: 0, held: 0, errors: 0, queued: 0, p50_ms: 22, p99_ms: 95 } }),
  made({ handler: "conh-5", kind: "watch", script_id: "conh-tell", connection: "shop", operations: ["accept_return"], conditions: [{ in: "path", name: "return_id", equals: "4711" }], args: { channel: "store-refunds" }, stats: { ...NO_CALLS, matched: 8 } }),
  made({ handler: "conh-6", kind: "watch", script_id: "conh-copy", connection: "shop", operations: ["POST /orders"], enabled: false }),
  made({ handler: "conh-7", kind: "policy", script_id: "conh-ask", connection: "warehouse", operations: ["trino_execute"], running_version: 0, approved_by: "", stats: { matched: 5, denied: 0, held: 5, errors: 5, queued: 0, p50_ms: 0, p99_ms: 0 } }),
  made({ handler: "conh-8", kind: "transform", script_id: "conh-phone", connection: "warehouse", operations: ["trino_query"], protected: ["hive.hr.employees.phone"], cannot_run: "The code has no function “transform(call, result)” since version 5.", stats: { matched: 602, denied: 0, held: 0, errors: 602, queued: 0, p50_ms: 1, p99_ms: 3 } }),
  ...Array.from({ length: 11 }, (_, i) => made({ handler: `conh-r${i}`, kind: "policy", script_id: "conh-refunds", connection: "regional-operations-and-store-support-reporting-shop-read-only-1", operations: Array.from({ length: i + 1 }, (_, n) => `retrieve_the_sales_of_every_store_with_returns_and_exchanges_${n + 1}`), users: [LISA, DAVID, ME], stats: { ...NO_CALLS, matched: i * 7 } })),
];

const failure = (id: string, minutes: number, more: Partial<HandlerFailure> = {}): HandlerFailure => ({
  id, handler_id: "conh-1", version: 3, user: DAVID, call: { tool: "api_invoke_endpoint", operation: "accept_return", arguments: { path_params: { return_id: "4711" } } },
  prints: "reading the return 4711", error: "Line 14: the answer has no field “amount”", outcome: "require_approval", duration_ms: 31, at: ago(minutes), ...more,
});

let handlers: ConnectionHandler[] = START();
let next = 1;

export function resetMockConnectionHandlers(): void {
  mockAutomationChoices.forEach((a) => { a.version = STARTED.get(a.id)!; });
  handlers = START();
  next = 1;
}

const fits = (pattern: string, name: string) => new RegExp(`^${pattern.replace(/[.+?^${}()|[\]\\]/g, "\\$&").replace(/\*/g, ".*")}$`).test(name);
const RANK: Record<CallHandlerKind, number> = { policy: 0, transform: 1, watch: 2 };

export const connectionHandlerStore = {
  of: (connection: string) => handlers.filter((h) => fits(h.connection, connection)).sort((a, b) => RANK[a.kind] - RANK[b.kind] || a.order - b.order),
  one: (id: string) => handlers.find((h) => h.handler === id),
  add(script: string, body: Partial<ConnectionHandler> & { kind: CallHandlerKind; connection: string; approve?: boolean; version?: number }): ConnectionHandler {
    const { approve, version: _version, ...rest } = body;
    const a = automationOf(script);
    const h = made({ ...rest, handler: `conh-new-${next++}`, script_id: script, created_at: ago(0), order: handlers.length + 1, stats: NO_CALLS, ...(approve && { running_version: a.version, approved_by: ME }), ...(!approve && !a.running_defines && { running_version: 0, approved_by: "" }) });
    handlers.push(h);
    return h;
  },
  change(h: ConnectionHandler, { approve, version: _version, ...rest }: Partial<ConnectionHandler> & { approve?: boolean; version?: number }) {
    Object.assign(h, rest, approve ? { running_version: h.automation.version, waiting_version: 0, approved_by: ME } : {}, { version: String(Number(h.version) + 1) });
    return h;
  },
  /** Somebody saves a new version of the automation. */
  saveVersion(script: string) {
    const version = automationOf(script).version + 1;
    automationOf(script).version = version;
    handlers.filter((h) => h.script_id === script).forEach((h) => { h.automation = { ...h.automation, version }; h.waiting_version = version; });
    return version;
  },
  code: (version: number) => `def decide(call):\n    # Version ${version}\n    if at_night(call.at, from_hour=${16 + version}):\n        return platform.deny("Nothing can be deleted at night.")\n    return platform.allow()\n`,
  remove(id: string) { handlers = handlers.filter((h) => h.handler !== id); },
  order(ids: string[]) { ids.forEach((id, i) => { const h = handlers.find((x) => x.handler === id); if (h) h.order = i + 1; }); },
  failures: (id: string): HandlerFailure[] => (id === "conh-1" ? [failure("f1", 34), failure("f2", 210, { user: LISA, prints: "" }), failure("f3", 4000), failure("f4", 5200)] : []),
};

const call = (id: string, minutes: number, person: string, tool: string, operation: string, more: Partial<RecentCall> = {}): RecentCall => ({ id: `call-${id}`, at: ago(minutes), person, persona: "analyst", tool, operation, result: "worked", values_kept: true, ...more });

/** The calls of a connection, and what each one sent. */
export const mockRecentCalls: Record<string, (RecentCall & { sent: Record<string, unknown> })[]> = {
  shop: [
    { ...call("1", 38, LISA, "api_invoke_endpoint", "accept_return", { line: "return_id 4711", result: "waited" }), sent: { connection: "shop", operation_id: "accept_return", path_params: { return_id: "4711" } } },
    { ...call("2", 51, DAVID, "api_invoke_endpoint", "get_order", { line: "order_id 10482" }), sent: { connection: "shop", method: "GET", path: "/orders/10482" } },
    { ...call("3", 1210, ME, "api_invoke_endpoint", "delete_customer", { values_kept: false, result: "refused" }), sent: {} },
    { ...call("4", 1400, ME, "api_export", "list_orders", { line: "state sent" }), sent: { connection: "shop", operation_id: "list_orders", query_params: { state: "sent" }, name: "orders.csv" } },
  ],
  warehouse: [
    { ...call("5", 52, LISA, "trino_execute", "trino_execute", { line: "DELETE FROM hive.sales.returns WHERE store_id = 118", result: "waited" }), sent: { connection: "warehouse", sql: "DELETE FROM hive.sales.returns WHERE store_id = 118" } },
    { ...call("6", 140, DAVID, "trino_query", "trino_query", { line: "SELECT name, phone FROM hive.hr.employees" }), sent: { connection: "warehouse", sql: "SELECT name, phone FROM hive.hr.employees" } },
  ],
};
