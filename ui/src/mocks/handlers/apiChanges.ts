import { http, HttpResponse } from "msw";
import type {
  APICaller,
  APIUpstreamWarning,
} from "@/api/admin/hooks/apiChanges";

// What calls the operations of a connection, and what its vendor warned about
// (#2469). The changes of a description are in
// apiCatalogs.ts.

const ADMIN_BASE = "/api/v1/admin";
const DAY = 24 * 60 * 60 * 1000;
const at = (daysAgo: number) => new Date(Date.now() - daysAgo * DAY).toISOString();

const nightly: APICaller = {
  kind: "script", id: "6f1c2a9e-1b7e-4c55-9d2b-1f0f6e1d2a10", name: "nightly-revenue-sync", via: "source", connection: "stripe",
};
const refunds: APICaller = {
  kind: "prompt", id: "0d3e3a4c-2b1f-4a8e-9f3e-7f6c5b4a3d21", name: "refund-triage", via: "prompt", connection: "stripe",
};

/** What reads one order of the shop. */
const shopUses: APICaller[] = [
  { kind: "script", id: "script-001", name: "nightly-revenue-sync", via: "source", connection: "shop" },
  { kind: "prompt", id: "prompt-013", name: "Answer a complaint", via: "prompt", connection: "shop" },
];

const warnings: Record<string, APIUpstreamWarning[]> = {
  stripe: [
    {
      connection: "stripe", operation: "GetBalanceHistory", kind: "sunset", detail: "Tue, 30 Jun 2026 00:00:00 GMT",
      first_seen_at: at(3), last_seen_at: at(0), seen_count: 42, notified_at: at(3),
    },
  ],
};

export const apiChangeHandlers = [
  http.get(`${ADMIN_BASE}/api-catalogs/:id/specs/:name/operations/:operationId/used-by`, ({ params }) => {
    const op = String(params.operationId);
    const used = op === "GetBalanceHistory" || op === "GetChargesSearch" ? [nightly] : op === "PostRefunds" ? [refunds] : [];
    if (op === "get_order") return HttpResponse.json({ operation: op, used_by: shopUses });
    return HttpResponse.json({ operation: op, used_by: used });
  }),
  http.get(`${ADMIN_BASE}/connection-instances/api/:name/used-by`, ({ params }) => {
    const name = String(params.name);
    if (name !== "stripe") return HttpResponse.json({ connection: name, operations: [] });
    return HttpResponse.json({
      connection: name, catalog_id: "stripe-api-2025-01",
      operations: [
        { operation: "GetBalanceHistory", used_by: [nightly] },
        { operation: "PostRefunds", used_by: [refunds] },
      ],
    });
  }),
  http.get(`${ADMIN_BASE}/connection-instances/api/:name/warnings`, ({ params }) =>
    HttpResponse.json({ connection: String(params.name), warnings: warnings[String(params.name)] ?? [] }),
  ),
];
