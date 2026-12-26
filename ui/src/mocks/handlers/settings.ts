import { http, HttpResponse } from "msw";

import type { Recipients, ToldPerson } from "@/api/admin/hooks/settingSections";
import type { MapBounds, MapRegion } from "@/api/admin/hooks/mapRegions";
import { mockPersonOf } from "../data/accessPeople";
import { mockMapPresets } from "../data/maps";
import { mail, mapValues, maps } from "../data/settings";
import { hoursAgo, listedSections, meanwhile, mockSays, sectionsWithRoute, sectionView, store, valuesOf, type MockSection, type Values } from "../data/settingsStore";
import { settingsListHandlers } from "./settingsLists";

// Settings (#3502 to #3528): the sections with their versions, who an alert
// comes to, and the questions a form asks before it is saved.

const ADMIN = "/api/v1/admin";
const refused = (status: number, detail: string, more: object = {}) => HttpResponse.json({ type: "about:blank", title: detail, status, detail, ...more }, { status });

/** The answer to a save that was based on something older. */
export const changedSince = (by = "lisa.chang@example.com") =>
  refused(409, "Somebody changed this since you opened it.", { type: "urn:mcp-data-platform:problem:changed-since", changed_by: by, changed_at: hoursAgo(0.05) });

export const basedOn = (request: Request) => request.headers.get("If-Match")?.replace(/"/g, "");

async function save(s: MockSection, request: Request) {
  meanwhile(s);
  const version = basedOn(request);
  if (version !== undefined && version !== String(mockSays("fresh") ? 0 : s.version)) return changedSince(s.changed_by);
  const body = (await request.json()) as Values;
  const no = mockSays("refused") ? "The platform does not take this. One of the values cannot be used here." : s.refuse?.(body);
  if (no) return refused(400, no);
  store(s, body);
  return HttpResponse.json(valuesOf(s));
}

const PERSONAS = [
  { name: "admin", display_name: "Administrator", people: ["sarah.chen@example.com", "lisa.chang@example.com"] },
  { name: "analyst", display_name: "Analyst", people: Array.from({ length: 24 }, (_, i) => `analyst${i + 1}@example.com`) },
  { name: "data-engineer", display_name: "Data Engineer", people: ["emily.watson@example.com", "kevin.wilson@example.com"] },
  { name: "store-manager", display_name: "Store Manager", people: Array.from({ length: 9 }, (_, i) => `store${i + 1}@example.com`) },
  { name: "regional-director", display_name: "Regional Director", people: [] },
];
const CHANNELS = ["ops-alerts", "ops-email", "store-ops"];

function told(to: Recipients): ToldPerson[] {
  const through = (email: string) => to.personas.filter((p) => PERSONAS.find((x) => x.name === p)?.people.includes(email));
  const everybody = new Set([...to.people, ...to.personas.flatMap((p) => PERSONAS.find((x) => x.name === p)?.people ?? [])]);
  return [...everybody].map((email) => ({ email, named: to.people.includes(email), personas: through(email) }));
}

const NONE: Recipients = { people: [], personas: [], channels: [] };
const known = (name: string) => PERSONAS.find((p) => p.name === name);

function resolved(sent: Partial<Recipients>) {
  const to = { ...NONE, ...sent };
  const all = told(to);
  return {
    told: all,
    people: all.map((p) => p.email),
    channels: to.channels.filter((c) => CHANNELS.includes(c)).length,
    persona_options: PERSONAS.map((p) => ({ ...p, people: p.people.length })),
    unknown_personas: to.personas.filter((p) => !known(p)),
    empty_personas: to.personas.filter((p) => known(p)?.people.length === 0),
    unknown_channels: to.channels.filter((c) => !CHANNELS.includes(c) && c !== "old-chat"),
    disabled_channels: to.channels.filter((c) => c === "old-chat"),
    disconnected_channels: [],
    left: to.people.filter((p) => mockPersonOf(p)?.no_access),
    no_account: to.people.filter((p) => !p.endsWith("@example.com") || /^(ops|feedback|board)@/.test(p)),
  };
}

function testAlert(id: string) {
  const to = { ...NONE, ...(sectionView(id)?.settings as { recipients?: Recipients } | undefined)?.recipients };
  const channels = to.channels.map((name) => (name === "store-ops" ? { name, sent: false, reason: "not_in_channel" } : { name, sent: true }));
  return HttpResponse.json({ people: told(to), channels, channels_sent: channels.filter((c) => c.sent).length });
}

const MAIL_KINDS = [
  { typed: "refused@", failure: "recipient", detail: "The mail server does not take this address." },
  { typed: "signin@", failure: "sign_in", detail: "The mail server refused the sign-in name or the password." },
  { typed: "down@", failure: "unreachable", detail: "The mail server does not answer." },
  { typed: "sender@", failure: "sender", detail: "The mail server refused the sender address." },
];

const KEEP_STEP = 40;

function person(first: string, now: string[], then: string[], more: object = {}) {
  const held = (name: string, i: number) => ({ name, display_name: known(name)?.display_name ?? name, priority: 100 - i, external: false });
  return { email: `${first}@example.com`, now: now.map(held), then: then.map(held), ...more };
}

function rulePreview(combine: string) {
  if (combine === "priority") return { changes: [], more: 0, less: 0 };
  return {
    changes: [
      person("david.park", ["regional-director"], ["regional-director", "store-manager"], { gains_connections: ["shop"], gains_tool_names: ["save_asset", "manage_asset"] }),
      person("lisa.chang", ["admin"], ["admin", "data-engineer"], {}),
      person("emily.watson", ["data-engineer"], ["data-engineer", "store-manager"], { gains_connections: ["reports", "courier"] }),
    ],
    more: 2,
    less: 0,
  };
}

function addressAnswer(address: string) {
  const host = address.replace(/^https?:\/\//, "").split(/[/:]/)[0]!;
  if (/^(10|127|192\.168|172\.1[6-9])\./.test(host)) return { host, address: host, refused: true, not_found: false, says: `${host} is in a private network. The platform does not connect to it.` };
  if (host.startsWith("203.0.113.")) return { host, address: host, refused: true, not_found: false, says: `${host} is in 203.0.113.0/24, which the configuration file refuses.` };
  if (!host.includes(".")) return { host, refused: false, not_found: true, says: `No address is known for ${host}.` };
  return { host, address: "198.51.100.20", refused: false, not_found: false, says: `${host} leads to 198.51.100.20. The platform may connect to it.` };
}

const area = (b: MapBounds) => (b.max_lon - b.min_lon) * (b.max_lat - b.min_lat);

const mapHandlers = [
  http.post(`${ADMIN}/settings/maps/regions`, async ({ request }) => {
    const b = (await request.json()) as { preset?: string; id?: string; name?: string; bounds?: MapBounds };
    const preset = mockMapPresets.find((p) => p.id === b.preset);
    const id = b.id ?? preset?.id ?? "";
    if (mapValues.regions.some((r) => r.id === id)) return refused(400, "A region with this name exists already.");
    const region = { id, name: b.name ?? preset?.name ?? id, ...(preset ? { preset: preset.id } : {}), origin: "fetch", bounds: b.bounds ?? preset!.bounds, max_zoom: Number(maps.saved.max_zoom), state: "queued", progress_bytes: 0, total_bytes: 0 } as MapRegion;
    mapValues.regions = [...mapValues.regions, region as (typeof mapValues.regions)[number]];
    return HttpResponse.json(region, { status: 201 });
  }),
  http.post(`${ADMIN}/settings/maps/regions/:id/refresh`, ({ params }) => {
    mapValues.regions = mapValues.regions.map((r) => (r.id === params.id ? { ...r, state: "queued", error: undefined } : r));
    return HttpResponse.json({}, { status: 202 });
  }),
  http.delete(`${ADMIN}/settings/maps/regions/:id`, ({ params }) => {
    mapValues.regions = mapValues.regions.filter((r) => r.id !== params.id);
    return new HttpResponse(null, { status: 204 });
  }),
  http.post(`${ADMIN}/settings/maps/estimate`, async ({ request }) => {
    const { bounds } = (await request.json()) as { bounds: MapBounds };
    return mockSays("nosize") ? refused(503, "The map source did not answer. Try again later.", { failure: "source_silent" }) : HttpResponse.json({ size_bytes: Math.round(area(bounds) * 6_000_000) + 400_000, max_zoom: Number(maps.saved.max_zoom) });
  }),
  http.get(`${ADMIN}/settings/maps/buckets`, ({ request }) => (new URL(request.url).searchParams.get("connection") === "reports" ? HttpResponse.json({ buckets: ["map-files", "reports", "shop-data"] }) : refused(503, "The connection does not list its buckets."))),
];

const askHandlers = [
  http.post(`${ADMIN}/settings/smtp/test`, async ({ request }) => {
    const { to } = (await request.json()) as { to: string };
    if (!valuesOf(mail).enabled) return refused(409, "Email is turned off.");
    const kind = MAIL_KINDS.find((k) => to.startsWith(k.typed));
    return kind ? refused(503, kind.detail, { failure: kind.failure }) : HttpResponse.json({ status: "sent", to });
  }),
  http.get(`${ADMIN}/settings/smtp/recipient-status`, ({ request }) => {
    const to = new URL(request.url).searchParams.get("to") ?? "";
    return HttpResponse.json({ to, opted_out: to === "david.park@example.com" });
  }),
  http.post(`${ADMIN}/settings/storage/check-disks`, async ({ request }) => {
    const { master_url } = (await request.json()) as { master_url: string };
    return HttpResponse.json(master_url.includes("down") ? { answers: false } : { answers: true, free_bytes: 1.4 * 2 ** 40, servers: 3, unreached: ["http://seaweedfs-volume-2:8080"] });
  }),
  http.post(`${ADMIN}/settings/sites/check-domain`, async ({ request }) => {
    const { domain } = (await request.json()) as { domain: string };
    if (domain.includes("portal.")) return HttpResponse.json({ domain, state: "holds_portal", addresses: [], says: "The portal is at an address of this domain." });
    if (domain.includes("another")) return HttpResponse.json({ domain, state: "another", addresses: ["203.0.113.10"], says: "Something else answers at addresses under it, although they lead to the address of this portal. It is another portal, or a server in front of this one that does not pass on this domain yet." });
    if (domain.includes("nocert")) return HttpResponse.json({ domain, state: "unconfirmed", addresses: ["203.0.113.10"], says: `Addresses under it lead to the address of this portal. Whether it is this portal that answers could not be checked, because there is no valid certificate for *.${domain} yet.` });
    if (domain.includes("elsewhere")) return HttpResponse.json({ domain, state: "elsewhere", addresses: ["198.51.100.7"], says: "Addresses under it lead somewhere else, to 198.51.100.7." });
    if (domain.includes("nowhere")) return HttpResponse.json({ domain, state: "nowhere", addresses: [], says: `Addresses under it lead nowhere yet. Add a record for *.${domain} where the domain is managed.` });
    return HttpResponse.json({ domain, state: "here", addresses: ["203.0.113.10"], says: "Addresses under it lead to this portal." });
  }),
  http.get(`${ADMIN}/settings/sites/keep-preview`, ({ request }) => {
    const keep = Number(new URL(request.url).searchParams.get("keep"));
    return HttpResponse.json(keep === 0 ? { releases: 0, sites: 0 } : { releases: Math.max(0, KEEP_STEP - keep) * 3, sites: keep < KEEP_STEP ? 4 : 0 });
  }),
  http.get(`${ADMIN}/settings/personas/preview`, ({ request }) => HttpResponse.json(rulePreview(new URL(request.url).searchParams.get("combine") ?? ""))),
  http.post(`${ADMIN}/settings/refused-addresses/check`, async ({ request }) => HttpResponse.json(addressAnswer(((await request.json()) as { address: string }).address))),
  http.post(`${ADMIN}/settings/file-scan/test`, async ({ request }) => {
    const { address } = (await request.json()) as { address: string };
    return HttpResponse.json(address.includes("down") || mockSays("down") ? { answers: false, kind: "no_name", reason: "There is no computer with this name." } : { answers: true });
  }),
];

export const settingsHandlers = [
  http.get(`${ADMIN}/settings/sections`, () => HttpResponse.json(listedSections())),
  http.get(`${ADMIN}/settings/sections/:section`, ({ params }) => {
    const view = sectionView(String(params.section));
    return view ? HttpResponse.json(view) : refused(404, "There is no such section.");
  }),
  http.post(`${ADMIN}/settings/sections/:section/test`, ({ params }) => testAlert(String(params.section))),
  http.post(`${ADMIN}/settings/alert-recipients/resolve`, async ({ request }) => HttpResponse.json(resolved((await request.json()) as Partial<Recipients>))),
  ...mapHandlers,
  ...askHandlers,
  ...settingsListHandlers,
  ...sectionsWithRoute().flatMap((s) => [http.get(`${ADMIN}${s.path!}`, () => HttpResponse.json(valuesOf(s))), http.put(`${ADMIN}${s.path!}`, ({ request }) => save(s, request))]),
];
