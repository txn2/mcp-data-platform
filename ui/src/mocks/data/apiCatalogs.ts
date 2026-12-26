import type { ApiDescription, CatalogConnection, DescriptionFormat, OneCatalog, OperationUse } from "@/api/admin/hooks/apiCatalogs";
import type { APIChange, APICaller } from "@/api/admin/hooks/apiChanges";
import { mockAgo as ago } from "./access";
import { MOCK_ME } from "./accessPeople";
import { mockCatalogOps } from "./operations";

// API catalogs and their descriptions (#3457, #3458): every state a catalog
// can be in, enough of them for a second page, and the longest names.

const LISA = "lisa.chang@example.com";
const DAY_SECONDS = 86_400;
const ahead = (days: number) => ago(-days);

/** One as it is kept. What is counted from its parts is worked out when it is asked for. */
export interface MockCatalog extends Pick<OneCatalog, "id" | "name" | "version" | "description" | "connections" | "added_by" | "added_at" | "changed_by" | "changed_at" | "portal" | "knowledge"> {
  version_no: number;
  api_descriptions: ApiDescription[];
}

const FORMAT_WORDS: Record<DescriptionFormat, string> = { openapi: "OpenAPI 3.0", swagger: "Swagger 2.0", wsdl: "WSDL, changed to OpenAPI by the portal", graphql: "GraphQL" };

export function mockDescription(name: string, title: string, operations: number, more: Partial<ApiDescription> = {}): ApiDescription {
  const format = more.format ?? "openapi";
  return {
    name, title, operations, format, state: "ready", source: "url", url: `https://${name}.example/openapi.yaml`, in_use_since: ago(12), revision: "1",
    says: { title, version: "3.1", format: FORMAT_WORDS[format], example: { method: "GET", url: `https://api.${name}.example/v2/orders`, path: "/orders" } },
    search: { state: "ready", done: operations },
    ...((more.source ?? "url") === "url" && { looks: { every_seconds: DAY_SECONDS, ask_first: true, next: ahead(0.6), last: ago(0.4) } }),
    ...more,
  };
}

const api = (name: string, file?: boolean): CatalogConnection => ({ kind: "api", name, ...(file && { file }) });

function catalog(id: string, name: string, version: string, descriptions: ApiDescription[], more: Partial<MockCatalog> = {}): MockCatalog {
  // The server leaves out a version and a description that nobody gave.
  return { id, name, ...(version && { version }), connections: [], added_by: MOCK_ME, added_at: ago(200), knowledge: false, version_no: 1, api_descriptions: descriptions, ...more };
}

const LONG = "Regional operations and store support reporting API for all districts, with orders, returns and deliveries";

export const mockCatalogSeed = (): MockCatalog[] => [
  catalog("shop-3", "Shop", "3", [
    mockDescription("default", "Shop API", mockCatalogOps("shop-3").ops.length, {
      url: "https://api.shop.example/openapi.yaml", state: "change_waits", summary: "Orders, returns, customers and stores of the web shop.",
      waiting: { id: "change-shop-2", at: ago(0.3), from_version: "3.1", to_version: "3.2", removed: 1, changed: 2, outdated: 1, added: 3 },
    }),
  ], { description: "Orders, returns, customers and stores of the web shop.", connections: [api("shop"), api("web-store"), api("till", true)], added_at: ago(41), changed_by: LISA, changed_at: ago(9) }),
  catalog("shop-2", "Shop", "2", [mockDescription("default", "Shop API", 14, { url: "https://api.shop.example/v2/openapi.yaml", says: { title: "Shop API", version: "2.9", format: FORMAT_WORDS.openapi } })], { description: "The old version. It is switched off in spring.", connections: [api("shop-kiosk")], added_at: ago(420) }),
  catalog("customer-notes-1", "Customer system", "1", [mockDescription("default", "Customer system", mockCatalogOps("customer-notes-1").ops.length, { format: "graphql", url: undefined, state: "ready", looks: { every_seconds: DAY_SECONDS, ask_first: false, last: ago(0.2), next: ahead(0.8) }, says: { title: "Customer system", format: FORMAT_WORDS.graphql } })], { description: "Notes and contacts of the sales team.", connections: [{ kind: "graphql", name: "customer-notes" }], added_by: LISA, added_at: ago(77) }),
  catalog("invoices-12", "Invoices", "12", [
    mockDescription("default", "Invoice service", mockCatalogOps("invoices-12").ops.length, {
      format: "wsdl", source: "file", url: undefined, state: "search_failed", looks: { every_seconds: 0, ask_first: true },
      search: { state: "failed", done: 0, tries: 5, error: "The service that prepares the search did not answer: connection refused." },
      says: { title: "Invoice service", format: FORMAT_WORDS.wsdl, example: { method: "POST", url: "https://erp.example/Invoices.svc", path: "/GetInvoice" } },
    }),
  ], { description: "Reads and sends invoices of the accounting system.", connections: [api("invoices")], added_by: LISA, added_at: ago(300) }),
  catalog("salesforce-rest-2025-01", "Salesforce REST", "2025-01", [
    mockDescription("sobjects", "Records", 78, { url: "https://crm.example/openapi/sobjects.json", summary: "Reads and changes the records of the sales team." }),
    mockDescription("query", "Queries", 42, { url: "https://crm.example/openapi/query.json", state: "not_checked", looks: { every_seconds: DAY_SECONDS, ask_first: true, last: ago(0.1), next: ahead(0.9), error: "The address answered 503. The description in use stays." } }),
  ], { description: "The records and queries of the sales system.", connections: [api("acme-crm")], added_at: ago(330) }),
  catalog("stripe-api-2025-01", "Stripe API", "2025-01", [
    mockDescription("core", "Payments", 54, { url: "https://billing.example/openapi/core.json", own_title: "Payments", base_path: "/v1" }),
    mockDescription("billing", "Billing", 36, { source: "text", url: undefined, looks: undefined }),
  ], { description: "Payments, refunds and subscriptions.", connections: [api("acme-billing-api"), api("acme-billing-test")], added_at: ago(340), knowledge: true }),
  catalog("github-rest-2025-01", "GitHub REST", "2025-01", [mockDescription("repos", "Repositories", 61, { url: "https://code.example/openapi.json", state: "search_preparing", search: { state: "preparing", done: 44 } })], { added_at: ago(345) }),
  catalog("weather-1", "Weather", "1", [], { description: "Weather at every store, for the deliveries.", added_at: ago(1) }),
  catalog("old-crm-7", "Old CRM", "7", [mockDescription("default", "Old CRM", 31, { format: "swagger", source: "file", url: undefined, looks: undefined })], { description: "Replaced by the customer system.", added_by: LISA, added_at: ago(900) }),
  catalog("platform-admin", "Portal administration", "", [mockDescription("default", "Portal administration", 412, { source: "portal", url: undefined, looks: undefined })], { portal: true, description: "The administration of this portal.", connections: [api("platform-admin", true)], added_by: undefined, added_at: ago(12) }),
  catalog("util", "Portal tools", "", [mockDescription("default", "Portal tools", 9, { source: "portal", url: undefined, looks: undefined })], { portal: true, description: "Small helpers such as fetching a file from an address.", connections: [api("util", true)], added_by: undefined, added_at: ago(12) }),
  catalog("regional-operations-and-store-support-reporting-api-2026-12-and-the-districts", LONG, "2026-12-preview.14+build.20261224", [
    mockDescription("orders-returns-and-deliveries-of-all-districts-and-regions-2026", LONG, 1240, { url: `https://${"regional-operations.".repeat(5)}example/${"a-very-long-path/".repeat(8)}openapi.yaml`, summary: LONG.repeat(3) }),
  ], { description: `${LONG}. `.repeat(8), connections: Array.from({ length: 23 }, (_, i) => api(`regional-operations-and-store-support-reporting-${i + 1}`)), added_by: LISA, added_at: ago(500) }),
  ...Array.from({ length: 78 }, (_, i) => catalog(`supplier-${i + 1}-1`, `Supplier ${i + 1}`, "1", [mockDescription("default", `Supplier ${i + 1}`, (i % 8) + 1, { url: `https://supplier-${i + 1}.example/openapi.json` })], { description: `Prices and deliveries of supplier ${i + 1}.`, connections: i % 5 ? [api(`supplier-${i + 1}`)] : [], added_at: ago(20 + i) })),
];

const nightly: APICaller = { kind: "script", id: "script-001", name: "nightly-revenue-sync", via: "source", connection: "shop" };
const refunds: APICaller = { kind: "prompt", id: "prompt-001", name: "refund-triage", via: "prompt", connection: "shop" };

/** What calls the operations of a description. */
export const mockUses: Record<string, OperationUse[]> = {
  "shop-3/default": [{ kind: "script", id: "script-001", name: "nightly-revenue-sync", operations: 2 }, { kind: "prompt", id: "prompt-001", name: "refund-triage", operations: 1 }, { kind: "endpoint", id: "endpoint-9", name: "web-shop / new order", operations: 1 }],
  "stripe-api-2025-01/core": [{ kind: "script", id: "script-001", name: "nightly-revenue-sync", operations: 1 }],
};

export const mockVendorChangeSeed = (): Record<string, APIChange[]> => ({
  "shop-3/default": [
    {
      id: "change-shop-2", catalog_id: "shop-3", spec_name: "default", status: "pending", trigger: "schedule", created_at: ago(0.3), summary: "",
      report: {
        from_version: "3.1", to_version: "3.2",
        added: [{ id: "cancelReturn", method: "POST", path: "/returns/{id}/cancel", summary: "Cancel a return" }, { id: "listCarriers", method: "GET", path: "/carriers", summary: "List carriers" }, { id: "readCarrier", method: "GET", path: "/carriers/{id}", summary: "One carrier" }],
        removed: [{ id: "searchReturns", method: "GET", path: "/returns/search", summary: "Search returns", used_by: [nightly] }],
        changed: [{ id: "createReturn", method: "POST", path: "/returns", summary: "Create a return", parts: ["request_body", "parameters"], used_by: [refunds] }, { id: "listOrders", method: "GET", path: "/orders", summary: "List orders", parts: ["responses"], used_by: [nightly] }],
        deprecated: [{ id: "listStores", method: "GET", path: "/stores", summary: "List stores" }],
      },
    },
    { id: "change-shop-1", catalog_id: "shop-3", spec_name: "default", status: "applied", trigger: "schedule", created_at: ago(30), decided_at: ago(29), decided_by: LISA, summary: "", report: { from_version: "3.0", to_version: "3.1", added: [{ id: "listStores", method: "GET", path: "/stores", summary: "List stores" }], removed: [], changed: [], deprecated: [] } },
    { id: "change-shop-0", catalog_id: "shop-3", spec_name: "default", status: "discarded", trigger: "manual", created_at: ago(60), decided_at: ago(60), decided_by: MOCK_ME, summary: "", report: { from_version: "3.0", to_version: "3.0", added: [], removed: [{ id: "listOrders", method: "GET", path: "/orders", summary: "List orders", used_by: [nightly] }], changed: [], deprecated: [] } },
  ],
});
