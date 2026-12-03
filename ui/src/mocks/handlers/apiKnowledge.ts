import { http, HttpResponse } from "msw";
import type { CatalogKnowledge, CatalogKnowledgeInput } from "@/api/admin/hooks/apiKnowledge";
import type { VendorLibrary, VendorTemplate, VendorTemplateSummary } from "@/api/portal/hooks/vendorTemplates";

// A catalog's vendor knowledge (#2880). The Stripe catalog has a knowledge
// URL, one trusted connection, imported pages and automations and an update
// waiting for review, so every part of the section renders populated; every
// other catalog has none.

const ADMIN_BASE = "/api/v1/admin";
const PORTAL_BASE = "/api/v1/portal";
const STRIPE = "stripe-api-2025-01";
const DAY = 24 * 60 * 60 * 1000;
const at = (daysAgo: number) => new Date(Date.now() - daysAgo * DAY).toISOString();

function stripeKnowledge(): CatalogKnowledge {
  return {
    catalog: STRIPE, configured: true, url: "https://docs.stripe.example/platform.tar.gz?key=••••••",
    hold: true, refresh_interval_seconds: 86400, vendor: "Stripe", entry: "overview",
    last_checked_at: at(0), last_result: "held", last_applied_at: at(4), updated_by: "admin@acme.example.com",
    connections: [{ name: "acme-billing", trusted: true }, { name: "acme-billing-test", trusted: false }],
    trusted: true,
    pages: [
      { slug: "overview", title: "When to use the Stripe API", version: 3, status: "serving", hidden: false },
      { slug: "limits", title: "Stripe limits", version: 2, status: "serving", hidden: false },
      { slug: "webhooks", title: "Webhook retries", version: 1, status: "serving", hidden: true },
      { slug: "migrate", title: "", version: 0, status: "held", reason: "Names a tool this platform doesn't have: stripe_sync", hidden: false },
    ],
    automations: [
      { name: "refund_report", kind: "template", version: 1, status: "serving" },
      { name: "pagination", kind: "library", version: 3, status: "serving", loaders: { "2": 2, "3": 1 } },
      { name: "backfill_all", kind: "template", status: "skipped", reason: "Tests cover 64% of statements, under the 80% every saved script needs" },
    ],
    pending: {
      id: "kc-2", catalog: STRIPE, status: "pending", trigger: "schedule", created_by: "", created_at: at(0),
      report: {
        pages: [
          { name: "limits", change: "changed", before: "## Limits\n- 100 read requests per second.\nList calls return 100 objects a page.", after: "## Limits\n- 200 read requests per second.\nList calls return 100 objects a page.\nSearch is limited to 20 requests per second." },
          { name: "retries", change: "added", after: "## Retries\nRetry a 429 after the Retry-After header." },
          { name: "legacy", change: "removed", before: "Old page." },
        ],
        automations: [{ name: "pagination", kind: "library", change: "changed", version: 4, from: 3 }],
        held: [], skipped: [],
      },
    },
    history: [
      {
        id: "kc-1", catalog: STRIPE, status: "applied", trigger: "schedule", created_by: "", created_at: at(4),
        report: { pages: [{ name: "overview", change: "changed" }, { name: "limits", change: "changed" }], automations: [{ name: "pagination", kind: "library", change: "changed", version: 3, from: 2 }], held: [], skipped: [] },
      },
      {
        id: "kc-0", catalog: STRIPE, status: "applied", trigger: "manual", created_by: "admin@acme.example.com", created_at: at(8),
        report: { first: true, pages: [{ name: "overview", change: "added" }, { name: "limits", change: "added" }, { name: "webhooks", change: "added" }], automations: [{ name: "refund_report", kind: "template", change: "added", version: 1 }, { name: "pagination", kind: "library", change: "added", version: 2 }], held: [], skipped: [] },
      },
    ],
  };
}

function emptyKnowledge(catalog: string): CatalogKnowledge {
  return {
    catalog, configured: false, url: "", hold: false, refresh_interval_seconds: 0, vendor: "", entry: "",
    last_result: "", connections: [], trusted: false, pages: [], automations: [], history: [],
  };
}

let stripe = stripeKnowledge();

const templates: VendorTemplateSummary[] = [
  { catalog: STRIPE, vendor: "Stripe", name: "refund_report", description: "Lists yesterday's refunds by reason and saves them as a table.", version: 1 },
];

const refundReport: VendorTemplate = {
  ...templates[0]!,
  source: 'load("lib:stripe-api-2025-01/pagination@3", "each_page")\n\ndef main():\n    """Lists yesterday\'s refunds."""\n    rows = each_page(run.params["connection"], "GetRefunds")\n    platform.export(rows, name = "refunds")\n',
  params: [{ name: "connection", type: "enum", values: ["acme-billing"], default: "acme-billing", ui: { connection: "catalog" } }],
  flow: {
    ok: true, edges: [], groups: [],
    nodes: [
      { id: "n1", role: "reads", kind: "api", title: "api_invoke_endpoint", subtitle: "acme-billing · GET /v1/refunds", detail: [], computed: false, line: 5, end_line: 5, loops: [] },
      { id: "n2", role: "reads", kind: "query", title: "trino_query", subtitle: "warehouse · finance.customers", detail: [], computed: false, line: 6, end_line: 6, loops: [] },
      { id: "n3", role: "writes", kind: "export", title: "platform.export", subtitle: "your library", detail: [], computed: false, line: 7, end_line: 7, loops: [] },
    ],
  },
  outside: ["n2"],
  connections: ["acme-billing"],
};

const libraries: VendorLibrary[] = [{ name: `${STRIPE}/pagination`, vendor: "Stripe", version: 2, latest: 3, trusted: true }];

export const apiKnowledgeHandlers = [
  http.get(`${ADMIN_BASE}/api-catalogs/:id/knowledge`, ({ params }) =>
    HttpResponse.json(params.id === STRIPE ? stripe : emptyKnowledge(String(params.id))),
  ),
  http.put(`${ADMIN_BASE}/api-catalogs/:id/knowledge`, async ({ params, request }) => {
    const body = (await request.json()) as CatalogKnowledgeInput;
    if (params.id !== STRIPE) return HttpResponse.json(emptyKnowledge(String(params.id)));
    stripe = { ...stripe, hold: body.hold, refresh_interval_seconds: body.refresh_interval_seconds };
    return HttpResponse.json(stripe);
  }),
  http.delete(`${ADMIN_BASE}/api-catalogs/:id/knowledge`, () => new HttpResponse(null, { status: 204 })),
  http.post(`${ADMIN_BASE}/api-catalogs/:id/knowledge/check`, () => HttpResponse.json({ result: "unchanged" })),
  http.post(`${ADMIN_BASE}/api-catalogs/:id/knowledge/accept`, () => {
    stripe = { ...stripe, pending: undefined, last_result: "applied" };
    return HttpResponse.json({ result: "applied" });
  }),
  http.post(`${ADMIN_BASE}/api-catalogs/:id/knowledge/discard`, () => {
    stripe = { ...stripe, pending: undefined };
    return new HttpResponse(null, { status: 204 });
  }),
  http.post(`${ADMIN_BASE}/api-catalogs/:id/knowledge/pages/:slug/hide`, ({ params }) => {
    stripe = { ...stripe, pages: stripe.pages.map((p) => (p.slug === params.slug ? { ...p, hidden: true } : p)) };
    return new HttpResponse(null, { status: 204 });
  }),
  http.post(`${ADMIN_BASE}/api-catalogs/:id/knowledge/pages/:slug/restore`, ({ params }) => {
    stripe = { ...stripe, pages: stripe.pages.map((p) => (p.slug === params.slug ? { ...p, hidden: false } : p)) };
    return new HttpResponse(null, { status: 204 });
  }),
  http.get(`${PORTAL_BASE}/vendor-templates`, () => HttpResponse.json({ templates })),
  http.get(`${PORTAL_BASE}/vendor-templates/:catalog/:name`, ({ params }) =>
    params.catalog === STRIPE && params.name === "refund_report"
      ? HttpResponse.json(refundReport)
      : HttpResponse.json({ detail: "not found" }, { status: 404 }),
  ),
  http.post(`${PORTAL_BASE}/vendor-templates/:catalog/:name/use`, async ({ request }) => {
    const body = (await request.json()) as { name: string };
    return HttpResponse.json({ id: "script-001", name: body.name, version: 1 }, { status: 201 });
  }),
  http.get(`${PORTAL_BASE}/scripts/:id/vendor-libraries`, ({ params }) =>
    HttpResponse.json({ libraries: params.id === "script-001" ? libraries : [] }),
  ),
];
