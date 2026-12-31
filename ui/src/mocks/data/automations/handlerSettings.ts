import type { FailedRequest, FileNow, OfHandler, SourceKind } from "@/api/automations/of";
import type { HandlerFailure } from "@/api/admin/hooks/connectionHandlers";
import type { HandlerType } from "@/api/automations/types";
import { assetNamed } from "../assetStore";
import { fileNamed, rowOfFile } from "../fileStore";
import { DANA, LEE, ago } from "../projectStore";

// What is set for each kind of handler of the mock portal, and the sources and
// files that one can choose (#3409 to #3414).

const ALEX = "david.park@example.com";
const LONG = "Compare the sales, the stock and the returns of all regions and stores with the same week of the year before";

const EVERYONE = { personas: [], users: [], everyone: true, conditions: [], args: {}, protected: [], items_path: "", plan: false, plan_margin: 0, writes: {}, timeout_ms: 2000 };

const USUAL: Partial<Record<HandlerType, Partial<OfHandler>>> = {
  policy: { ...EVERYONE, connection: "shop", operations: ["accept_return"], on_failure: "hold" },
  transform: { ...EVERYONE, connection: "shop", operations: [], on_failure: "fail", protected: ["body.customer.phone"] },
  watch: { ...EVERYONE, connection: "shop", operations: ["accept_return"], on_failure: "" },
  webhook: { event_source: "store-system" },
  data: { file: "mcp:resource:res-prices", approvers: [] },
  project: { project: "prj_web", project_name: "Northwind website", sub_projects: true, events: ["state", "late"], only_when: [{ what: "State", is: "Blocked" }] },
  integration: { operation: "site_routing" },
};

/** What is set otherwise than usual, by the id of the handler. */
const OWN: Record<string, Partial<OfHandler>> = {
  "au-hours-h2": { event_source: "form-holiday-opening-hours" },
  "au-prices-h1": { event_source: "supplier-prices" },
  "au-prices-h2": { file: "mcp:resource:res-prices", approvers: ["emily.watson@example.com", "persona:finance-executive"] },
  "au-questions-h2": { event_source: "customer-mail" },
  "au-count-h1": { file: "mcp:resource:res-gone", file_name: "Old stock.csv" },
  "au-refunds-h2": { event_source: "supplier-prices" },
  "au-refunds-h4": { conditions: [{ in: "body", name: "currency", equals: "USD" }], items_path: "lines", plan: true, plan_margin: 10 },
  "au-refunds-h5": { operations: ["get_customer", "list_customers", "GET /orders/*"], everyone: false, personas: ["inventory-analyst"], users: [LEE, DANA] },
  "au-longest-h6": { event_source: "regional-operations-and-store-support-of-all-regions-and-districts" },
  "au-longest-h7": { file: "mcp:asset:ast-long" },
};

export const settingsOf = (id: string, type: HandlerType): Record<string, unknown> => ({ ...USUAL[type], ...OWN[id] });

export interface MockSource {
  name: string;
  title?: string;
  kind: SourceKind;
  enabled: boolean;
  events: number;
  last_at?: string;
  waiting?: number;
  skipped?: number;
}

const source = (name: string, kind: SourceKind, events: number, last: number | null, more: Partial<MockSource> = {}): MockSource => ({ name, kind, enabled: true, events, ...(last !== null && { last_at: ago(last) }), ...more });

export const SOURCES: MockSource[] = [
  source("store-system", "system", 1240, 4),
  source("supplier-prices", "system", 212, 38, { waiting: 3 }),
  source("card-payments", "system", 0, null),
  source("old-tills", "system", 0, 190_000, { enabled: false }),
  source("customer-mail", "mailbox", 41, 65, { skipped: 14, waiting: 100 }),
  source("orders-database", "database", 96, 12),
  source("form-holiday-opening-hours", "form", 12, 44, { title: "Holiday opening hours" }),
  source("form-audience-export", "form", 0, null, { title: "Audience Export" }),
  source("regional-operations-and-store-support-of-all-regions-and-districts", "system", 9, 700),
];
export const sourceNamed = (name: unknown) => SOURCES.find((s) => s.name === name);

/** The newest event of a source. What it holds came from outside. */
export function lastEvent(s: MockSource) {
  if (!s.last_at) return undefined;
  const body = s.kind === "form"
    ? { store: "Berlin", date: "2026-12-31", opens: "10:00", closes: "14:00", note: "<b>Closed</b> on January 1" }
    : { event: "price.changed", item: "48210", price: { amount: "12.50", currency: "USD" }, stores: ["north-1", "north-2"] };
  return { event: { id: "evt_81", source: s.name, received_at: s.last_at, body }, encrypted: s.kind === "form" ? ["bank_account"] : [], too_large: s.kind === "database" };
}

const file = (kind: FileNow["kind"], id: string, name: string, owner: string, version: number, minutes: number, folder?: string): FileNow => ({ kind, id, name, owner, version, saved_at: ago(minutes), ...(folder && { folder }) });

const FILES: FileNow[] = [
  file("resource", "res-prices", "Price list 2027.xlsx", "sarah.chen@example.com", 14, 2900, "suppliers/prices"),
  file("asset", "ast-long", `${LONG}.xlsx`, "emily.watson@example.com", 1204, 700),
];

/** The file of a reference, from the stores that the lists of files and assets read. */
export function fileNow(ref: unknown): FileNow | undefined {
  const known = FILES.find((f) => `mcp:${f.kind}:${f.id}` === ref);
  if (known) return known;
  const [, kind, id = ""] = /^mcp:(resource|asset):(.+)$/.exec(String(ref)) ?? [];
  if (kind === "asset") {
    const a = assetNamed(id);
    return a && { kind: "asset", id, name: a.name, owner: a.owner_email, version: a.current_version, saved_at: a.updated_at };
  }
  const f = kind === "resource" ? fileNamed(id) : undefined;
  if (!f) return undefined;
  const r = rowOfFile(f);
  return { kind: "resource", id, name: r.name, owner: r.uploader_email, version: r.version, folder: r.path, saved_at: r.updated_at };
}

const REQUESTS: [message: string, status: number, took: number, minutes: number][] = [
  ["The store “999” does not exist.", 500, 210, 38],
  ["No answer after 10 seconds. The request was stopped.", 504, 10_000, 190],
  ["Line 31: the date “31 November” does not exist.", 500, 95, 1500],
];
const FAILING: Record<string, number> = { "au-questions-h1": 20, "au-refunds-h3": 3, "au-hours-h1": 1 };

export const failedRequests = (id: string, form: boolean): FailedRequest[] =>
  Array.from({ length: FAILING[id] ?? 0 }, (_, i) => {
    const [error, status, duration_ms, at] = REQUESTS[i % REQUESTS.length]!;
    return { id: `req-${i}`, method: form ? "POST" : "GET", status, error, duration_ms, created_at: ago(at + i * 190), version: 5 };
  });

/** Policies and transforms whose code failed, by the id of the handler. */
const BROKEN: Record<string, number> = { "au-limit-h1": 3, "au-hide-h1": 100, "au-refunds-h4": 2 };

export const callFailures = (id: string): HandlerFailure[] =>
  Array.from({ length: BROKEN[id] ?? 0 }, (_, i) => ({
    id: `cf-${i}`,
    handler_id: id,
    version: 3,
    user: [LEE, DANA, ALEX][i % 3]!,
    call: { tool: "api_invoke_endpoint", operation: "accept_return", arguments: { path_params: { return_id: String(4711 + i) } } },
    prints: i % 3 === 1 ? "" : `reading the return ${4711 + i}`,
    error: ["Line 14: the answer has no field “amount”", "It took longer than 2 seconds", "Line 22: the connection “warehouse” did not answer"][i % 3]!,
    outcome: "require_approval",
    duration_ms: 31,
    at: ago(38 + i * 90),
  }));

/** Which version runs on calls, and the one that nobody approved yet. */
const APPROVED: Record<string, [running: number, waiting: number]> = { "au-refunds": [2, 3], "au-limit": [0, 3] };
export function approvalOf(automation: string, version: number) {
  const [running, waiting] = APPROVED[automation] ?? [version, 0];
  return { running_version: running, approved_by: running ? ALEX : "", waiting_version: waiting };
}
export const approveVersion = (automation: string, version: number) => { APPROVED[automation] = [version, 0]; };
