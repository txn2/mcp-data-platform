import { http, HttpResponse } from "msw";

import type { Attention } from "@/api/admin/hooks/dashboard";
import { FAILING, mockApiActivity, mockCallActivity, mockCopyHistory, mockHealth, mockHours } from "../data/dashboard";
import { mockFailedCount } from "../data/indexing";
import { mockWaitingEmails } from "../data/deliveries";
import { noDatabase, problem } from "./answers";

// The Dashboard (#3435 to #3437, internal/admin/dashboardapi).
// localStorage["mock-persona"] = "no-database" is a server that records no
// calls and has no metrics server.

const DASHBOARD = "/api/v1/admin/dashboard";
const MINUTE = 60_000;

const ago = (minutes: number) => new Date(Date.now() - minutes * MINUTE).toISOString();
const asked = (request: Request) => new URL(request.url).searchParams;

function attention(): Attention {
  const checked_at = new Date().toISOString();
  if (noDatabase()) return { checked_at, items: [], not_checked: [{ what: "connections", why: "no_metrics" }, { what: "copies", why: "no_metrics" }, { what: "calls", why: "not_recorded" }] };
  const billing = mockApiActivity("1h", FAILING)?.now;
  const waiting = mockWaitingEmails();
  const failed = mockFailedCount();
  return {
    checked_at,
    not_checked: [],
    items: [
      { kind: "system_not_answering", tab: "health", name: "object_storage", at: ago(32) },
      { kind: "connection_failing", tab: "api", name: FAILING, connection: { connection: FAILING, requests: billing?.requests || 100, failed: billing?.failed_there || 19, usual: 0.008, since: ago(95) } },
      { kind: "copy_memory", tab: "health", count: 1, name: "mcp-data-platform-6c9f7d8b5-9wlzt", others: 2 },
      ...(waiting > 0 ? [{ kind: "mail_not_answering", tab: "deliveries" as const, count: waiting, most_tries: 5 }] : []),
      ...(failed > 0 ? [{ kind: "not_indexed", tab: "indexing" as const, count: failed }] : []),
    ],
  };
}

export const dashboardHandlers = [
  http.get(`${DASHBOARD}/attention`, () => HttpResponse.json(attention())),
  http.get(`${DASHBOARD}/mcp`, ({ request }) => {
    const at = asked(request).get("at") ?? "7d";
    const answer = mockCallActivity(at);
    return HttpResponse.json(noDatabase() ? { ...answer, recording: false, before: undefined } : answer);
  }),
  http.get(`${DASHBOARD}/rhythm`, ({ request }) => {
    if (noDatabase()) return HttpResponse.json({ metrics: "off", hours: [] });
    return HttpResponse.json({ metrics: "on", hours: mockHours(asked(request).get("of") === "came_in" ? "came_in" : "calls") });
  }),
  http.get(`${DASHBOARD}/api`, ({ request }) => {
    if (noDatabase()) return HttpResponse.json({ metrics: "off" });
    const q = asked(request);
    const answer = mockApiActivity(q.get("at") ?? "7d", q.get("connection") ?? undefined, q.get("endpoint") ?? undefined);
    return answer ? HttpResponse.json(answer) : problem(404, "There is no connection with this name.");
  }),
  http.get(`${DASHBOARD}/health`, ({ request }) => {
    const answer = mockHealth(asked(request).get("at") ?? "24h");
    return HttpResponse.json(noDatabase() ? { ...answer, metrics: "off", copies: [], sites: { recording: false, copies: [] } } : answer);
  }),
  http.get(`${DASHBOARD}/health/copies/:name`, ({ params, request }) => {
    const answer = mockCopyHistory(String(params.name), asked(request).get("at") ?? "24h");
    return answer ? HttpResponse.json(answer) : problem(404, "Nothing was measured of this copy in this time.");
  }),
];
