import { http, HttpResponse } from "msw";

import type { ApiKey, KeyWishes } from "@/api/admin/hooks/apiKeys";
import { mockAgo, mockPersonaOf } from "../data/access";
import { MOCK_ME } from "../data/accessPeople";
import { mockApiKeys, mockKeyAccess, mockKeyPersonas, mockKeyRow, mockKeyText, mockOnlyRole, mockOwnerOf, type MockKey } from "../data/apiKeys";
import { mockList, mockPlace, type MockList } from "../serverList";
import { bulkAnswer, lastUsed, LAST_USED, noDatabase, problem, stale } from "./answers";
import { mockUndo } from "./shared";

// Keys (#3486, internal/admin/keysapi).

const KEYS = "/api/v1/admin/api-keys";

const STATES: Record<string, string> = { ended: "Ended", owner_no_access: "Its owner has No access", nothing: "Can use nothing", ends_soon: "Ends within 7 days", works: "Works" };
const text = (a?: string, b?: string) => (a ?? "").localeCompare(b ?? "");
const madeBy = (k: ApiKey) => (k.set_in === "file" ? "file" : k.made_by_owner ? "owner" : (k.created_by ?? "unknown"));

const list: MockList<ApiKey> = {
  rows: "keys",
  id: (k) => k.name,
  text: mockKeyText,
  filters: {
    state: (k) => [k.state], belongs_to: (k) => [k.belongs_to], persona: (k) => (k.access.personas.length ? k.access.personas.map((p) => p.name) : ["none"]),
    last_used: (k) => [!k.last_used_at && k.created_at && k.created_at < k.use_known_since! ? "unknown" : lastUsed(k.last_used_at)], made_by: (k) => [madeBy(k)], set_in: (k) => [k.set_in], attention: (k) => [k.attention ?? "none"],
  },
  sorts: { name: (a, b) => a.label.toLowerCase().localeCompare(b.label.toLowerCase()), last: (a, b) => text(a.last_used_at, b.last_used_at), end: (a, b) => text(a.expires_at ?? "9", b.expires_at ?? "9"), made: (a, b) => text(a.created_at, b.created_at) },
  order: (a, b) => a.label.toLowerCase().localeCompare(b.label.toLowerCase()),
  labels: {
    state: (v) => STATES[v] ?? v, belongs_to: (v) => (v === "person" ? "A person" : "A program"), persona: (v) => (v === "none" ? "None" : (mockPersonaOf(v)?.display_name ?? v)),
    last_used: (v) => LAST_USED[v] ?? v, set_in: (v) => (v === "file" ? "The configuration file" : "The portal"), attention: (v) => ({ unconfirmed: "Has to be confirmed", was_contact: "Acted as its contact before" })[v] ?? "Nothing",
    made_by: (v) => ({ owner: "Its owner", file: "The configuration file", unknown: "Not known" })[v] ?? v,
  },
};

const keys = () => mockApiKeys.all.filter((k) => !noDatabase() || k.set_in === "file");
const rows = () => keys().map(mockKeyRow);
const byName = (name: unknown) => mockApiKeys.all.find((k) => k.name === String(name));
const gone = () => problem(404, "This key does not exist any more.");
const value = () => Array.from({ length: 8 }, () => Math.floor(Math.random() * 2 ** 32).toString(16).padStart(8, "0")).join("");
const DAYS: Record<string, number> = { "24h": 1, "7d": 7, "30d": 30, "90d": 90, "1y": 365 };

function endOf(ends: string) {
  if (ends === "never") return undefined;
  return DAYS[ends] ? mockAgo(-DAYS[ends]) : new Date(`${ends}T23:59:59`).toISOString();
}

const rolesOf = ({ persona, roles }: KeyWishes) => {
  const p = persona ? mockPersonaOf(persona) : undefined;
  return p ? [mockOnlyRole(p)!] : (roles ?? []);
};

/** Why a name cannot be used. */
function taken(name: string) {
  if (/^user:/i.test(name)) return "Names that begin with user: are only for keys that people make themselves.";
  if (name && !/^[A-Za-z0-9._-]+$/.test(name)) return "A name can have the letters a to z and A to Z, numbers, and . _ -.";
  return byName(name) ? "There is a key with this name already." : undefined;
}

export const apiKeyHandlers = [
  http.get(`${KEYS}/list`, ({ request }) => {
    const all = rows();
    return mockList(request, all, list, { broken: all.filter((k) => ["ended", "owner_no_access", "nothing"].includes(k.state)).length, attention: all.filter((k) => k.attention).length, can_make: !noDatabase() });
  }),
  http.get(`${KEYS}/name-available`, ({ request }) => {
    const reason = taken(new URL(request.url).searchParams.get("name") ?? "");
    return HttpResponse.json({ available: !reason, reason });
  }),
  http.get(`${KEYS}/personas`, () => HttpResponse.json(mockKeyPersonas())),
  http.post(`${KEYS}/preview`, async ({ request }) => {
    const wish = (await request.json()) as KeyWishes;
    const roles = rolesOf(wish);
    return HttpResponse.json({ access: mockKeyAccess({ owner: wish.owner, roles }), roles, owner: mockOwnerOf(wish.owner) });
  }),
  http.post(`${KEYS}/bulk`, async ({ request }) => {
    const sent = (await request.json()) as { action: string; ids: string[] };
    return bulkAnswer(sent, (name) => {
      const k = byName(name);
      if (!k) return "key not found";
      if (k.set_in === "file") return "it is set in the configuration file";
      mockApiKeys.all = mockApiKeys.all.filter((x) => x !== k);
      return undefined;
    });
  }),
  http.post(KEYS, async ({ request }) => {
    const wish = (await request.json()) as KeyWishes & { name: string };
    const reason = taken(wish.name);
    if (reason) return problem(byName(wish.name) ? 409 : 400, reason);
    const made: MockKey = { name: wish.name, description: wish.description, owner: wish.owner, contact: wish.contact, roles: rolesOf(wish), set_in: "portal", expires_at: endOf(wish.ends ?? "never"), calls: 0, created_at: mockAgo(0), created_by: MOCK_ME, version: 1 };
    mockApiKeys.all.push(made);
    return HttpResponse.json({ key: mockKeyRow(made), value: value() }, { status: 201 });
  }),
  http.get(`${KEYS}/:name`, ({ params, request }) => {
    const all = rows();
    const one = all.find((k) => k.name === params.name);
    return one ? HttpResponse.json({ ...one, place: mockPlace(request, all, list, one.name) }) : gone();
  }),
  http.patch(`${KEYS}/:name`, async ({ params, request }) => {
    const k = byName(params.name);
    if (!k) return gone();
    const refused = stale(request, k.version, "lisa.chang@example.com");
    if (refused) return refused;
    const wish = (await request.json()) as Partial<KeyWishes>;
    const before = { ...k };
    Object.assign(k, {
      description: wish.description ?? k.description, contact: wish.contact ?? k.contact, roles: wish.persona || wish.roles ? rolesOf(wish as KeyWishes) : k.roles,
      expires_at: wish.ends ? endOf(wish.ends) : k.expires_at, version: k.version + 1,
    });
    return HttpResponse.json({ key: mockKeyRow(k), undo: mockUndo(() => Object.assign(k, before, { version: k.version + 1 })) });
  }),
  http.post(`${KEYS}/:name/confirm`, ({ params }) => {
    const k = byName(params.name);
    if (!k) return gone();
    Object.assign(k, { attention: undefined, version: k.version + 1 });
    return HttpResponse.json({ key: mockKeyRow(k) });
  }),
  http.post(`${KEYS}/:name/replace`, ({ params }) => {
    const k = byName(params.name);
    if (!k) return gone();
    Object.assign(k, { last_used_at: undefined, calls: 0, created_at: mockAgo(0), created_by: MOCK_ME, version: k.version + 1 });
    return HttpResponse.json({ key: mockKeyRow(k), value: value() });
  }),
  http.delete(`${KEYS}/:name`, ({ params }) => {
    const k = byName(params.name);
    if (!k) return gone();
    mockApiKeys.all = mockApiKeys.all.filter((x) => x !== k);
    return HttpResponse.json({ status: "deleted" });
  }),
];
