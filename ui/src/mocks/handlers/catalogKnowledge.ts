import { http, HttpResponse } from "msw";

import type { CatalogKnowledge, CatalogKnowledgeInput, KnowledgePageView } from "@/api/admin/hooks/apiKnowledge";
import { mockAgo as ago } from "../data/access";
import { MOCK_ME } from "../data/accessPeople";
import { problem, stale } from "./answers";

// What the vendors of API catalogs publish for assistants (#3459): one with an
// update that waits, one whose last look failed, one that no connection lets
// in, and one that is not read yet.

const BASE = "/api/v1/admin/api-catalogs/:id/knowledge";
const DAY = 86_400;

const page = (slug: string, title: string, version: number, summary: string, more: Partial<KnowledgePageView> = {}): KnowledgePageView => ({ slug, title, version, summary, status: "serving", hidden: false, ...more });

function empty(catalog: string): CatalogKnowledge {
  return { catalog, configured: false, url: "", hold: false, refresh_interval_seconds: DAY, vendor: "", entry: "", last_result: "", connections: [{ name: "shop", trusted: false }], trusted: false, pages: [], automations: [], history: [] };
}

const LIMITS = "## Limits\n\n- 100 read requests per second.\n\nList calls return 100 objects a page.\n";

const waiting = (catalog: string): CatalogKnowledge => ({
  ...empty(catalog),
  configured: true, url: "https://docs.stripe.example/platform.tar.gz?key=••••••", hold: true, vendor: "Stripe", entry: "overview",
  next_check_at: ago(-0.7), last_checked_at: ago(0.3), last_result: "held", last_applied_at: ago(4), updated_by: MOCK_ME, revision: "1",
  connections: [{ name: "acme-billing-api", trusted: true }, { name: "acme-billing-test", trusted: false }], trusted: true,
  pages: [
    page("overview", "When to use the Stripe API", 3, "What the billing API is for, when a report is better, and the limits that shape a workflow."),
    page("limits", "Stripe limits", 2, "How many calls a second are answered."),
    page("webhooks", "Webhook retries", 1, "What happens when a webhook is not answered.", { hidden: true }),
    page("refunds", "Refunds", 4, "Whole and partial refunds.", { status: "held", reason: "It names a tool that this portal does not have: stripe_sync." }),
    page("migrate", "", 0, "", { status: "held", reason: "It names a tool that this portal does not have: stripe_sync." }),
  ],
  automations: [
    { name: "refund_report", kind: "template", description: "Lists yesterday's refunds by reason and saves them as a table.", version: 1, status: "serving" },
    { name: "pagination", kind: "library", description: "Reads every page of a long result.", version: 3, status: "serving", loaders: { "2": 2, "3": 1 } },
    { name: "backfill_all", kind: "template", status: "skipped", reason: "Its tests cover 64% of it. An automation of the portal needs 80%." },
  ],
  pending: {
    id: "update-2", catalog, status: "pending", trigger: "schedule", created_by: "", created_at: ago(0.3),
    report: {
      pages: [
        { name: "limits", title: "Stripe limits", change: "changed", version: 3, from: 2, before: LIMITS, after: `${LIMITS.replace("100 read", "200 read")}\nSearch is limited to 20 requests per second.\n` },
        { name: "retries", title: "Try again after a failure", change: "added", version: 1, after: "## Retries\n\nTry a 429 again after the time in the Retry-After header.\n" },
        { name: "legacy", title: "The old API", change: "removed", before: "The old API is switched off in spring.\n" },
      ],
      automations: [{ name: "pagination", kind: "library", change: "changed", version: 4, from: 3 }],
      held: [], skipped: [{ kind: "page", name: "keys", reason: "It names a tool that this portal does not have: shop_admin." }],
    },
  },
  history: [
    { id: "update-1", catalog, status: "applied", trigger: "schedule", created_by: "", created_at: ago(4), report: { pages: [{ name: "overview", title: "When to use the Stripe API", change: "changed" }, { name: "limits", title: "Stripe limits", change: "changed" }], automations: [{ name: "pagination", kind: "library", change: "changed", version: 3, from: 2 }], held: [], skipped: [] } },
    { id: "update-0", catalog, status: "discarded", trigger: "schedule", created_by: "", created_at: ago(30), decided_by: "lisa.chang@example.com", decided_at: ago(29), report: { pages: [{ name: "overview", title: "When to use the Stripe API", change: "removed" }], automations: [], held: [], skipped: [] } },
    { id: "update-first", catalog, status: "applied", trigger: "manual", created_by: MOCK_ME, created_at: ago(60), report: { first: true, pages: [{ name: "overview", title: "When to use the Stripe API", change: "added" }, { name: "limits", title: "Stripe limits", change: "added" }, { name: "webhooks", title: "Webhook retries", change: "added" }], automations: [{ name: "refund_report", kind: "template", change: "added", version: 1 }, { name: "pagination", kind: "library", change: "added", version: 2 }], held: [], skipped: [] } },
  ],
});

const seed = (): Record<string, CatalogKnowledge> => ({
  "stripe-api-2025-01": waiting("stripe-api-2025-01"),
  "salesforce-rest-2025-01": {
    ...empty("salesforce-rest-2025-01"), configured: true, url: "https://knowledge.crm.example/portal.zip", hold: true, vendor: "CRM Works", entry: "page-1", connections: [{ name: "acme-crm", trusted: true }], trusted: true, revision: "1",
    last_checked_at: ago(0.2), next_check_at: ago(-0.8), last_result: "failed", last_error: "https://knowledge.crm.example/portal.zip answered 404 Not Found.", last_applied_at: ago(40),
    pages: Array.from({ length: 34 }, (_, i) => page(`page-${i + 1}`, i === 4 ? `How the ${"records and queries and reports ".repeat(6)}belong together` : `Records and queries ${i + 1}`, (i % 4) + 1, "How to read and change the records.", i === 9 ? { hidden: true } : {})),
  },
  "invoices-12": { ...empty("invoices-12"), configured: true, url: "https://erp.example/knowledge.zip", hold: true, revision: "1", connections: [{ name: "invoices", trusted: false }] },
  "customer-notes-1": { ...empty("customer-notes-1"), configured: true, url: "https://notes.example/knowledge.zip", hold: true, revision: "1", connections: [{ name: "customer-notes", trusted: true }], trusted: true, next_check_at: ago(-0.01) },
});

let known = seed();
export function resetCatalogKnowledgeMock() {
  known = seed();
}

const of = (id: unknown) => known[String(id)] ?? empty(String(id));
const masked = (url: string) => url.replace(/=[^&]*/g, "=••••••");
const gone = () => new HttpResponse(null, { status: 204 });

const decide = (decision: "accept" | "discard") =>
  http.post(`${BASE}/${decision}`, ({ params, request }) => {
    const k = of(params.id);
    const asked = new URL(request.url).searchParams.get("change");
    if (k.pending?.id !== asked) return problem(409, "this update was decided already", { type: "urn:mcp-data-platform:problem:changed-since", changed_by: "lisa.chang@example.com", changed_at: ago(0) });
    const update = { ...k.pending!, status: decision === "accept" ? ("applied" as const) : ("discarded" as const), decided_by: MOCK_ME, decided_at: ago(0) };
    known[String(params.id)] = { ...k, pending: undefined, last_result: decision === "accept" ? "applied" : k.last_result, last_applied_at: ago(0), history: [update, ...k.history] };
    return decision === "accept" ? HttpResponse.json({ result: "applied" }) : gone();
  });

const hide = (action: "hide" | "restore") =>
  http.post(`${BASE}/pages/:slug/${action}`, ({ params }) => {
    const k = of(params.id);
    known[String(params.id)] = { ...k, pages: k.pages.map((p) => (p.slug === params.slug ? { ...p, hidden: action === "hide" } : p)) };
    return gone();
  });

export const catalogKnowledgeHandlers = [
  http.get(BASE, ({ params }) => HttpResponse.json(of(params.id))),
  http.put(BASE, async ({ params, request }) => {
    const k = of(params.id);
    const refused = stale(request, k.revision ?? "", "lisa.chang@example.com");
    if (refused) return refused;
    const { url, ...settings } = (await request.json()) as CatalogKnowledgeInput;
    if (url?.includes("gone")) return problem(400, "Type a full address that starts with https://.", { type: "urn:mcp-data-platform:problem:url" });
    known[String(params.id)] = { ...k, ...settings, configured: true, url: url ? masked(url) : k.url, updated_by: MOCK_ME, revision: String(Number(k.revision ?? 0) + 1), next_check_at: settings.refresh_interval_seconds ? ago(-0.01) : undefined };
    return HttpResponse.json(of(params.id));
  }),
  http.delete(BASE, ({ params }) => {
    const k = of(params.id);
    known[String(params.id)] = { ...empty(k.catalog), connections: k.connections, trusted: k.trusted, pages: k.pages, history: k.history };
    return gone();
  }),
  http.post(`${BASE}/check`, ({ params }) => {
    const k = of(params.id);
    const failed = k.last_result === "failed";
    known[String(params.id)] = { ...k, last_checked_at: ago(0), last_result: failed ? "failed" : "unchanged" };
    return HttpResponse.json(failed ? { result: "failed", error: k.last_error } : { result: "unchanged" });
  }),
  decide("accept"),
  decide("discard"),
  hide("hide"),
  hide("restore"),
];
