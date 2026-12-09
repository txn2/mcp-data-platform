import { http, HttpResponse } from "msw";
import type { OAuthClient, OAuthClientInput } from "@/api/admin/hooks/oauthClients";

// OAuth client admin routes (#2958). Like the server, only a registration and
// a new secret answer with one.

const BASE = "/api/v1/admin/oauth-clients";

const seed = (): OAuthClient[] => [
  {
    client_id: "claude-desktop",
    name: "claude-desktop",
    redirect_uris: ["http://localhost"],
    source: "configuration",
    added_at: "2026-01-10T09:00:00Z",
  },
  {
    client_id: "mcp_7f3k2a9c",
    name: "Gemini",
    redirect_uris: ["https://app.example.com/oauth/callback", "https://app.example.com/oauth/callback-2"],
    source: "portal",
    added_at: "2026-12-01T09:00:00Z",
    added_by: "jane@example.com",
  },
  {
    client_id: "mcp_1b8d44e0",
    name: "Old pilot",
    redirect_uris: ["https://pilot.example.com/cb"],
    source: "portal",
    added_at: "2026-10-01T09:00:00Z",
    added_by: "jane@example.com",
    revoked_at: "2026-11-12T15:00:00Z",
    revoked_by: "jane@example.com",
  },
];

let clients = seed();

export function resetOAuthClientsMock() {
  clients = seed();
}

const problem = (status: number, detail: string) => HttpResponse.json({ type: "about:blank", title: "", status, detail }, { status });

/** The client a request changes, or the refusal of it. */
function changing(id: unknown): OAuthClient | Response {
  const c = clients.find((x) => x.client_id === id && !x.revoked_at);
  if (!c) return problem(404, "there is no such OAuth client, or it was revoked");
  return c.source === "configuration" ? problem(409, "this client is defined in the configuration file, so it is changed there") : c;
}

const badURI = (b: OAuthClientInput) => b.redirect_uris.find((u) => u.includes("*"));

export const oauthClientHandlers = [
  http.get(BASE, () => HttpResponse.json({ enabled: true, clients })),
  http.post(BASE, async ({ request }) => {
    const b = (await request.json()) as OAuthClientInput;
    const bad = badURI(b);
    if (bad) return problem(400, `redirect URI "${bad}": a redirect URI is one address: it cannot hold *`);
    const c: OAuthClient = { ...b, client_id: "mcp_5d21c07be9f4a613", source: "portal", added_at: new Date().toISOString(), added_by: "admin@example.com" };
    clients = [c, ...clients];
    return HttpResponse.json({ ...c, client_secret: "example-secret-shown-once" }, { status: 201 });
  }),
  http.put(`${BASE}/:id`, async ({ params, request }) => {
    const c = changing(params.id);
    if (c instanceof Response) return c;
    Object.assign(c, (await request.json()) as OAuthClientInput);
    return HttpResponse.json(c);
  }),
  http.post(`${BASE}/:id/secret`, ({ params }) => {
    const c = changing(params.id);
    return c instanceof Response ? c : HttpResponse.json({ ...c, client_secret: "example-secret-made-again" });
  }),
  http.delete(`${BASE}/:id`, ({ params }) => {
    const c = changing(params.id);
    if (c instanceof Response) return c;
    c.revoked_at = new Date().toISOString();
    c.revoked_by = "admin@example.com";
    return HttpResponse.json(c);
  }),
];
