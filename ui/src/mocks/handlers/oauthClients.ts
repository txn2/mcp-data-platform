import { http, HttpResponse } from "msw";

import type { OAuthClient, OAuthClientInput } from "@/api/admin/hooks/oauthClients";
import { mockAgo as ago } from "../data/access";
import { MOCK_ME } from "../data/accessPeople";
import { mockList, mockPlace, type MockList } from "../serverList";
import { LAST_USED, lastUsed, noDatabase, problem, stale } from "./answers";
import { mockUndo } from "./shared";

// OAuth clients (#2958, #3487). Like the server, only a registration and a new
// secret answer with one. An administrator of a server without a database has
// no OAuth server either.

const BASE = "/api/v1/admin/oauth-clients";
const LISA = "lisa.chang@example.com";

const client = (name: string, client_id: string, redirect_uris: string[], more: Partial<OAuthClient>): OAuthClient => ({ id: client_id, client_id, name, redirect_uris, source: "portal", state: "works", people: 0, added_at: ago(1), version: "1", ...more });
const itself = (name: string, i: number): OAuthClient =>
  client(name, `${(0x5b1f0c7e + i * 7919).toString(16)}-9d42-4a86-b3e1-${700000000000 + i * 7717}`, [`http://localhost:${33000 + i * 37}/callback`], { source: "registered_itself", added_at: ago(i * 3 + 4), people: i % 9 ? 1 : 0, last_used_at: i % 9 ? ago(i * 2 + 1) : undefined });

const seed = (): OAuthClient[] => [
  client("Gemini", "mcp_7f3k2a9c41d0e6b8", ["https://gemini.example/oauth/callback", "https://gemini.example/oauth/callback/eu", "https://gemini-test.example/oauth/callback", "https://gemini-test.example/oauth/callback/eu"], { added_at: ago(41), added_by: MOCK_ME, people: 34, last_used_at: ago(0) }),
  client("Report builder", "mcp_19c0b7e2f5a84d63", ["https://reports.example.com/signin/return"], { added_at: ago(120), added_by: LISA, people: 9, last_used_at: ago(2) }),
  client("Claude", "5b1f0c7e-9d42-4a86-b3e1-70c9d2a4f615", ["https://claude.ai/api/mcp/auth_callback"], { source: "registered_itself", added_at: ago(88), people: 61, last_used_at: ago(0) }),
  client("Store tablet", "store-tablet", ["https://tablet.example.com/callback"], { source: "configuration", added_at: ago(300), people: 112, last_used_at: ago(0.01) }),
  client("Old warehouse app", "warehouse-app", ["https://warehouse.example.com/callback"], { source: "removed_configuration", added_at: ago(500), last_used_at: ago(210) }),
  client("Trial assistant", "mcp_aa04c6d9e1b27f35", ["https://trial.example.com/cb"], { state: "revoked", added_at: ago(70), added_by: LISA, last_used_at: ago(52), revoked_at: ago(50), revoked_by: MOCK_ME }),
  client("Regional operations and store support assistant for all districts, with reports and orders, number 1", `regional-${"operations-and-store-support-".repeat(4)}0123456789abcdef`, [`https://regional-operations.example.com/${"a-very-long-path-of-a-callback/".repeat(20)}`], { added_at: ago(620), added_by: LISA, people: 12_400, last_used_at: ago(400) }),
  ...Array.from({ length: 54 }, (_, i) => itself(["Code editor", "Desktop assistant", "Terminal assistant", "Notebook"][i % 4]!, i)),
];

let clients = seed();
let made = 0;

export function resetOAuthClientsMock() {
  clients = seed();
}

const SOURCES: Record<string, string> = { portal: "An administrator", registered_itself: "Itself", configuration: "The configuration file", removed_configuration: "Removed from the configuration file" };
const byName = (a: OAuthClient, b: OAuthClient) => a.name.toLowerCase().localeCompare(b.name.toLowerCase());
const text = (a?: string, b?: string) => (a ?? "").localeCompare(b ?? "");

const list: MockList<OAuthClient> = {
  rows: "clients",
  id: (c) => c.client_id,
  text: (c) => [c.name, c.client_id, ...c.redirect_uris, c.added_by],
  filters: { state: (c) => [c.state], source: (c) => [c.source], last_used: (c) => [lastUsed(c.last_used_at)] },
  sorts: { name: byName, added: (a, b) => text(a.added_at, b.added_at), people: (a, b) => a.people - b.people, last: (a, b) => text(a.last_used_at, b.last_used_at) },
  order: byName,
  labels: { state: (v) => (v === "revoked" ? "Revoked" : "Works"), source: (v) => SOURCES[v] ?? v, last_used: (v) => LAST_USED[v] ?? v },
};

/** The client a request changes, or the refusal of it. */
function changing(id: unknown): OAuthClient | Response {
  const c = clients.find((x) => x.client_id === id && x.state !== "revoked");
  if (!c) return problem(404, "there is no such OAuth client, or it was revoked");
  return c.source === "configuration" ? problem(409, "this client is defined in the configuration file, so it is changed there") : c;
}

const badURI = (b: OAuthClientInput) => b.redirect_uris.find((u) => u.includes(".."));
const refuses = (bad: string) => problem(400, `the server name of ${bad} is not valid. Copy it from the program again`);

export const oauthClientHandlers = [
  http.get(`${BASE}/list`, ({ request }) => mockList(request, clients, list, { enabled: !noDatabase() })),
  http.get(`${BASE}/:id`, ({ params, request }) => {
    const c = clients.find((x) => x.client_id === params.id);
    return c ? HttpResponse.json({ ...c, place: mockPlace(request, clients, list, c.client_id) }) : problem(404, "there is no such OAuth client");
  }),
  http.post(BASE, async ({ request }) => {
    const b = (await request.json()) as OAuthClientInput;
    const bad = badURI(b);
    if (bad) return refuses(bad);
    const c = client(b.name, `mcp_5d21c07be9f4a61${++made}`, b.redirect_uris, { added_at: ago(0), added_by: MOCK_ME });
    clients = [c, ...clients];
    return HttpResponse.json({ ...c, client_secret: "example-secret-shown-once" }, { status: 201 });
  }),
  http.put(`${BASE}/:id`, async ({ params, request }) => {
    const c = changing(params.id);
    if (c instanceof Response) return c;
    const refused = stale(request, c.version, LISA);
    if (refused) return refused;
    const b = (await request.json()) as OAuthClientInput;
    const bad = badURI(b);
    if (bad) return refuses(bad);
    const before = { ...c };
    Object.assign(c, b, { version: String(Number(c.version) + 1) });
    return HttpResponse.json({ ...c, undo: mockUndo(() => Object.assign(c, before, { version: String(Number(c.version) + 1) })) });
  }),
  http.post(`${BASE}/:id/secret`, ({ params }) => {
    const c = changing(params.id);
    return c instanceof Response ? c : HttpResponse.json({ ...c, client_secret: "example-secret-made-again" });
  }),
  http.delete(`${BASE}/:id`, ({ params }) => {
    const c = changing(params.id);
    if (c instanceof Response) return c;
    Object.assign(c, { state: "revoked", people: 0, revoked_at: ago(0), revoked_by: MOCK_ME });
    return HttpResponse.json(c);
  }),
];
