import { http, HttpResponse } from "msw";

import type { SecretChange, SecretRow, SecretValueInput } from "@/api/admin/hooks/secrets";
import type { SecretInput } from "@/api/admin/types";
import { mockAgo, mockPersonaOf } from "../data/access";
import { MOCK_ME } from "../data/accessPeople";
import { mockSecretDetails, mockSecretOf, mockSecretRow, mockSecretsOf, mockStored, type MockSecret } from "../data/secrets";
import { mockList, mockPlace, type MockList } from "../serverList";
import { bulkAnswer, lastUsed, LAST_USED, problem, stale } from "./answers";
import { mockUndo } from "./shared";

// Stored secret admin routes (#2051, #3488, #3489, internal/admin/secretapi).
// Like the server, nothing returned ever carries a value.

const SECRETS = "/api/v1/admin/secrets";

/** waitingSecrets names the secrets with no value yet (#3199), which a connection naming one waits for. */
export const waitingSecrets = () => mockStored().filter((s) => s.waiting).map((s) => s.name);

const STATES: Record<string, string> = {
  not_stored: "Not stored", waiting: "Waiting for its value", refused: "The service refused it", cannot_use: "Something cannot use it", ran_out: "Its value has run out",
  runs_out_soon: "Its value runs out within 30 days", not_used: "Not used", works: "Works",
};
const PERSONAS: Record<string, string> = { all: "All", own_runs: "Only its own runs", not_set: "Not set" };
const USES: Record<string, string> = { application_identity: "Sign-in to applications", bot_check: "Bot checks of endpoints", script_token: "Tokens signed by automations" };

function personasOf(s: SecretRow) {
  if (s.state === "not_stored") return ["not_set"];
  if (s.application) return ["own_runs"];
  return s.allow_personas.length ? s.allow_personas : ["all"];
}

const text = (a = "", b = "") => a.localeCompare(b);
const byName = (a: SecretRow, b: SecretRow) => text(a.name, b.name);
const list: MockList<SecretRow> = {
  rows: "secrets",
  id: (s) => s.name,
  text: (s) => [s.name, s.placeholder, s.description, ...s.allow_connections, ...s.allow_personas.map((p) => mockPersonaOf(p)?.display_name ?? p), s.application, ...s.used_by.names],
  filters: {
    state: (s) => [s.state], sent_to: (s) => s.allow_connections, persona: personasOf, project: (s) => (s.projects.length ? s.projects.map((p) => p.id) : ["none"]),
    last_used: (s) => [!s.last_used_at && s.state !== "not_stored" && s.created_at < s.use_known_since! ? "unknown" : lastUsed(s.last_used_at)],
  },
  sorts: { name: byName, value: (a, b) => text(a.value_set_at, b.value_set_at), last: (a, b) => text(a.last_used_at, b.last_used_at), changed: (a, b) => text(a.updated_at, b.updated_at) },
  order: byName,
  labels: {
    state: (v) => STATES[v] ?? v, sent_to: (v) => USES[v] ?? v, persona: (v) => PERSONAS[v] ?? mockPersonaOf(v)?.display_name ?? v,
    project: (v) => mockSecretsOf.all.flatMap((s) => s.projects).find((p) => p.id === v)?.name ?? "None", last_used: (v) => LAST_USED[v] ?? v,
  },
};

/** localStorage["mock-no-secret-key"] is a server that has no key to encrypt with. */
const canStore = () => !globalThis.localStorage?.getItem("mock-no-secret-key");
const rowsNow = () => mockSecretsOf.all.map(mockSecretRow);
const gone = () => problem(404, "secret not found");
const LISA = "lisa.chang@example.com";

const detailsOf = (s: MockSecret, request: Request) => ({ ...mockSecretDetails(s), can_store: canStore(), place: mockPlace(request, rowsNow(), list, s.name) });

function touch(s: MockSecret, change: Partial<MockSecret>) {
  Object.assign(s, change, { updated_at: mockAgo(0), updated_by: MOCK_ME, version: s.version + 1 });
}

const TOTP = { algorithm: "SHA1", digits: 6, period: 30 };
const valued = ({ kind, value_ends_on }: Pick<SecretValueInput, "kind" | "value_ends_on">): Partial<MockSecret> => ({ kind, value_ends_on, waiting: false, totp: kind === "totp" ? TOTP : undefined, value_set_at: mockAgo(0), value_set_by: MOCK_ME });

const NEEDS_VALUE = "invalid secret: value is required when a secret is created; send waiting to enter it later";

/** Why what was sent for a secret is refused. */
function refusal(name: string, body: SecretInput, prior: MockSecret | undefined, request: Request) {
  if (prior && request.headers.get("If-Match")?.includes("0")) return problem(409, "There is a secret with this name already.");
  if (!prior && !body.value && !body.waiting) return problem(400, NEEDS_VALUE);
  if (body.allow_connections.length === 0) return problem(400, "invalid secret: allow_connections must name at least one connection");
  return /^[a-z0-9][a-z0-9_.-]{0,62}$/.test(name) ? undefined : problem(400, "invalid secret: the name is not valid");
}

function made(name: string): MockSecret {
  const wished = mockSecretsOf.all.find((s) => s.name === name);
  mockSecretsOf.all = mockSecretsOf.all.filter((s) => s !== wished);
  const s: MockSecret = { name, description: "", kind: "value", waiting: true, allow_connections: [], allow_personas: [], created_by: MOCK_ME, updated_by: MOCK_ME, created_at: mockAgo(0), updated_at: mockAgo(0), calls: 0, uses: wished?.uses ?? [], projects: wished?.projects ?? [], version: 0 };
  mockSecretsOf.all.push(s);
  return s;
}

/** Deletes one. A name that something still uses stays in the list as not stored. */
function remove(name: string) {
  const s = mockSecretOf(name);
  if (!s) return "secret not found";
  const { uses, projects } = s;
  mockSecretsOf.all = mockSecretsOf.all.filter((x) => x !== s);
  if (uses.length) Object.assign(made(name), { uses, projects, not_stored: true, waiting: false });
  return undefined;
}

export const secretHandlers = [
  http.get(SECRETS, () => HttpResponse.json({ secrets: mockStored() })),
  http.get(`${SECRETS}/list`, ({ request }) => {
    const all = rowsNow();
    const missing = all.filter((s) => s.state === "waiting" || s.state === "not_stored");
    const stopped = [...new Set(missing.flatMap((s) => s.used_by.names))];
    return mockList(request, all, list, { can_store: canStore(), waiting: all.filter((s) => s.waiting).length, not_stored: all.filter((s) => s.state === "not_stored").length, stopped: { names: stopped.slice(0, 3), total: stopped.length } });
  }),
  http.get(`${SECRETS}/name-available`, ({ request }) => {
    const available = !mockSecretOf(new URL(request.url).searchParams.get("name") ?? "");
    return HttpResponse.json({ available, reason: available ? undefined : "There is a secret with this name already." });
  }),
  http.post(`${SECRETS}/bulk`, async ({ request }) => bulkAnswer((await request.json()) as { action: string; ids: string[] }, remove)),
  http.get(`${SECRETS}/:name`, ({ params }) => {
    const found = mockSecretOf(String(params.name));
    return found ? HttpResponse.json(found) : gone();
  }),
  http.get(`${SECRETS}/:name/details`, ({ params, request }) => {
    const found = mockSecretOf(String(params.name));
    return found ? HttpResponse.json(detailsOf(found, request)) : gone();
  }),
  http.put(`${SECRETS}/:name`, async ({ params, request }) => {
    const name = String(params.name);
    const body = (await request.json()) as SecretInput & { value_ends_on?: string };
    const prior = mockSecretOf(name);
    const refused = refusal(name, body, prior, request);
    if (refused) return refused;
    const s = prior ?? made(name);
    const { description, allow_connections, allow_personas } = body;
    touch(s, { description, allow_connections, allow_personas, ...(body.value ? valued({ kind: body.kind ?? s.kind, value_ends_on: body.value_ends_on }) : {}) });
    return HttpResponse.json(mockSecretRow(s), { status: prior ? 200 : 201 });
  }),
  http.put(`${SECRETS}/:name/value`, async ({ params, request }) => {
    const s = mockSecretOf(String(params.name));
    if (!s) return gone();
    const body = (await request.json()) as SecretValueInput;
    touch(s, { ...valued(body), uses: s.uses.map((u) => ({ ...u, refused: false })) });
    return HttpResponse.json(detailsOf(s, request));
  }),
  http.patch(`${SECRETS}/:name`, async ({ params, request }) => {
    const s = mockSecretOf(String(params.name));
    if (!s) return gone();
    const refused = stale(request, s.version, LISA);
    if (refused) return refused;
    const change = (await request.json()) as SecretChange;
    const before = { ...s };
    if (change.allow_connections?.includes("bot_check")) change.allow_personas = [];
    touch(s, { ...change, value_ends_on: change.value_ends_on === undefined ? s.value_ends_on : change.value_ends_on || undefined });
    return HttpResponse.json({ ...detailsOf(s, request), undo: mockUndo(() => Object.assign(s, before, { version: s.version + 1 })) });
  }),
  http.get(`${SECRETS}/:name/code`, ({ params }) => {
    const s = mockSecretOf(String(params.name));
    if (!s) return gone();
    if (s.waiting) return problem(409, `secret ${s.name} has no value yet. An administrator enters it under Admin, Secrets.`);
    if (!s.totp) return problem(409, "this secret holds a value, not an authenticator seed, so it has no code");
    return HttpResponse.json({ code: "482913", seconds_left: s.totp.period - (Math.floor(Date.now() / 1000) % s.totp.period), totp: s.totp });
  }),
  http.delete(`${SECRETS}/:name`, ({ params }) => (remove(String(params.name)) ? gone() : new HttpResponse(null, { status: 204 }))),
];
