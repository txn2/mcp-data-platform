import { http, HttpResponse } from "msw";

import { dns, domainAddresses, fillDNS } from "../siteDNS";

// What other pages of the portal ask about sites: the home page, applications,
// resources and the settings.

export const siteElsewhereHandlers = [
  http.get("/api/v1/portal/shared-sites", () =>
    HttpResponse.json({
      environments: [
        { site: "partner-review", environment: "dev", address: "https://partner-review--dev.pages.example.net", online: true },
        { site: "partner-review", environment: "staging", address: "https://staging.partner.example.com", online: false, message: "Back on Monday at 8:00 AM. We are moving to the new schedule.", owner_email: "marcus.johnson@example.com" },
        { site: "store-finder", environment: "prod", address: "https://stores.example.com/", online: true, owner_email: "lisa.chang@example.com" },
        { site: "shift-board", environment: "prod", address: "https://shifts.example.com/", online: false, owner_email: "lisa.chang@example.com" },
        { site: "spring-opening", environment: "prod", address: "", online: true, owner_email: "marcus.johnson@example.com" },
        { site: "store-finder", environment: "staging", address: "https://staging.stores.example.com/", online: true, owner_email: "lisa.chang@example.com" },
      ],
    }),
  ),
  http.get("/api/v1/portal/application-addresses/:name", ({ params }) => HttpResponse.json(params["name"] === "shop" ? { page_origin: "https://shop.pages.example.net", domains: ["shop.example.com"], page_origin_routing: { status: "ready", message: "", checked_at: "2026-01-14T09:00:00Z" } } : { page_origin: "", domains: [] })),
  http.post("/api/v1/admin/sites/dns-instructions", async ({ request }) => {
    const b = (await request.json()) as { hostname: string; text?: string; domain_addresses?: string[] };
    return HttpResponse.json(fillDNS(b.text ?? dns.text, b.hostname, b.domain_addresses ?? domainAddresses()));
  }),
  // Where a file answers on sites (#3568): one whose original name differs.
  http.get("/api/v1/resources/:id/site-addresses", ({ params }) => {
    const id = String(params.id);
    if (id !== "res-005") return HttpResponse.json({ addresses: [], others: false });
    const path = "handbook/runbooks/etl-runbook.md";
    return HttpResponse.json({
      addresses: [
        { site: "acme-docs", environment: "dev", address: `https://acme-docs--dev.pages.example.com/${path}` },
        { site: "acme-docs", environment: "prod", address: `https://docs.example.com/${path}` },
      ],
      others: true,
    });
  }),
  // A file a site serves from a mounted media folder goes only with force (#2591).
  http.delete("/api/v1/resources/:id", ({ params, request }) => {
    const served = String(params.id).startsWith("res-media-");
    if (served && new URL(request.url).searchParams.get("force") !== "true") {
      return HttpResponse.json(
        { detail: "1 site(s) serve this file from a mounted media folder; delete it with force=true to take it off their pages" },
        { status: 409 },
      );
    }
    return HttpResponse.json({ status: "deleted" });
  }),
];
