import { delay, http, HttpResponse } from "msw";
import type { AccessRequest } from "@/api/portal/hooks";
import type { AssetSharing, Share } from "@/api/portal/types";
import { LONG_NAME, LONG_WORD } from "./types";

// Who can open the gallery's items, kept and changed as the server would, so
// that the Share dialog can be used there. Each item is one state of it.

const BASE = "/api/v1/portal";
export const YOU = "priya.shah@example.com";
const at = (name: string) => `${name}@example.com`;
const NAMES: Record<string, string> = {
  [YOU]: "Priya Shah",
  [at("marcus.webb")]: "Marcus Webb",
  [at("lena.fischer")]: "Lena Fischer",
  [at("lena.abara")]: "Lena Abara",
  [at("sam.ortiz")]: "Sam Ortiz",
  [at("alex.rivera")]: "Alex Rivera",
  [at("refused.address")]: "Rae Fused",
  [at(LONG_WORD)]: LONG_NAME,
  ...Object.fromEntries(Array.from({ length: 40 }, (_x, i) => [at(`store.${i + 1}`), `Store ${i + 1}`])),
};
const PERSONAS = [
  { name: "analyst", display_name: "Analyst", member_count: 14 },
  { name: "finance", display_name: "Finance", member_count: 412 },
  { name: "store-managers", display_name: LONG_NAME, member_count: 1 },
];

const day = (days: number) => new Date(Date.now() + days * 86_400_000).toISOString();
let made = 0;
const grant = (s: Partial<Share>): Share => ({
  id: `gs-${++made}`, asset_id: "", token: `gallery-${made}`, created_by: YOU, permission: "viewer", access_mode: "restricted",
  revoked: false, access_count: 0, created_at: day(-3), mine: true, ...s,
});
const person = (name: string, more: Partial<Share> = {}) => grant({ shared_with_email: name.includes("@") ? name : at(name), ...more });
const link = (more: Partial<Share>) => grant({ access_mode: "public", expires_at: day(6), notice_text: "For staff of the North region.", ...more });
const team = () => [person("marcus.webb", { permission: "editor" }), grant({ shared_with_persona: "analyst" }), person("dana@partner.example"), person("sam.ortiz", { expires_at: day(3) })];

const shares: Record<string, Share[]> = {
  "gs-typical": team(),
  "gs-nobody": [],
  "gs-public": [...team(), link({ access_count: 4 })],
  "gs-ended": [link({ expires_at: day(-2) })],
  "gs-signed-in": [person("lena.fischer"), link({ access_mode: "authenticated", expires_at: undefined, notice_text: "" })],
  "gs-posted": [
    ...team(), link({ access_mode: "authenticated", expires_at: undefined }),
    link({ created_at: day(-9), expires_at: day(20), access_count: 12 }),
    link({ origin: "channel_post", posted_to: "#general (slack)", access_count: 1 }),
    link({ origin: "channel_post", posted_to: `#${LONG_WORD} (mattermost)`, access_mode: "authenticated", expires_at: undefined }),
  ],
  "gs-asked": team(),
  "gs-editor": [person("marcus.webb", { mine: false }), person("lena.fischer")],
  "gs-reader": [],
  "gs-long": [person(LONG_WORD, { permission: "editor" }), grant({ shared_with_persona: "store-managers" }), person(`${LONG_WORD}@partner.example`), ...Array.from({ length: 40 }, (_x, i) => person(`store.${i + 1}`))],
  "gs-file": [person("marcus.webb")],
  "gs-collection": [person("lena.fischer", { permission: "editor" })],
  "gs-prompt": [grant({ shared_with_persona: "analyst" })],
};
const sharing: Record<string, AssetSharing> = {
  "gs-editor": { role: "editor", editors_share: true, owner_email: at("marcus.webb") },
  "gs-reader": { role: "none", editors_share: false, owner_email: at("marcus.webb") },
};
const asks: AccessRequest[] = [["lena.abara", "I am preparing the quarterly review and need the sales figures."], [LONG_WORD, ""]].map(([who, message], i) => ({
  id: `ga-${i}`, target_type: "asset", target_id: "gs-asked", requester_email: at(who!), owner_email: YOU, message, status: "pending", created_at: day(-1 - i), expires_at: day(13),
}));

const held = (id: unknown) => shares[String(id)];
const refuse = (detail: string, status = 422) => HttpResponse.json({ detail }, { status });
const ends = (after?: string) => (after ? new Date(Date.now() + (after.endsWith("s") ? 1000 : 3_600_000) * parseInt(after, 10)).toISOString() : undefined);

/** One item's shares, read and added to. Files answer in an object of their own. */
const listed = (path: string, wrap: (s: Share[]) => object = (s) => s) => [
  http.get(`${path}/:id/shares`, async ({ params }) => {
    if (params.id === "gs-loads") await delay("infinite");
    if (params.id === "gs-fails") return refuse("The database did not answer.", 503);
    const own = held(params.id);
    return own ? HttpResponse.json(wrap(own.filter((s) => !s.revoked))) : undefined;
  }),
  http.post(`${path}/:id/shares`, async ({ params, request }) => {
    const own = held(params.id);
    if (!own) return undefined;
    const body = (await request.json()) as Partial<Share>;
    await delay(400);
    if (body.shared_with_email?.startsWith("refused.")) return refuse("That account is closed.");
    const share = grant({ shared_with_email: body.shared_with_email, shared_with_persona: body.shared_with_persona, permission: body.permission });
    own.push(share);
    return HttpResponse.json({ share, share_url: "" }, { status: 201 });
  }),
];

/** Anything about an item that is not the gallery's goes on to the portal's own mocks. */
export const shareHandlers = [
  http.get(`${BASE}/users`, ({ request }) => {
    const q = (new URL(request.url).searchParams.get("q") ?? "").toLowerCase();
    const users = Object.entries(NAMES)
      .filter(([email, name]) => q !== "" && `${email} ${name}`.toLowerCase().includes(q))
      .map(([email, name]) => ({ email, first_name: name.split(" ")[0], last_name: name.split(" ").slice(1).join(" "), confirmed: email !== at("lena.abara") }));
    return users.length > 0 ? HttpResponse.json({ users }) : undefined;
  }),
  http.get(`${BASE}/share-personas`, () => HttpResponse.json({ personas: PERSONAS })),
  ...listed(`${BASE}/assets`),
  ...listed(`${BASE}/collections`),
  ...listed(`${BASE}/prompts`),
  ...listed("/api/v1/resources", (s) => ({ shares: s })),
  http.get(`${BASE}/assets/:id/sharing`, ({ params }) => {
    const id = String(params.id);
    return id.startsWith("gs-") ? HttpResponse.json(sharing[id] ?? { role: "owner", editors_share: true, owner_email: YOU }) : undefined;
  }),
  http.put(`${BASE}/assets/:id/link`, async ({ params, request }) => {
    const own = held(params.id);
    if (!own) return undefined;
    const { expires_in, ...body } = (await request.json()) as Partial<Share> & { expires_in?: string };
    await delay(400);
    const live = own.find((s) => !s.revoked && !s.shared_with_email && !s.shared_with_persona && !s.posted_to && !(Date.parse(s.expires_at ?? "") < Date.now()));
    const share = live ?? link({ notice_text: "Proprietary & Confidential. Only share with authorized viewers." });
    if (!live) own.push(share);
    Object.assign(share, body, { expires_at: share.access_mode === "public" ? (ends(expires_in) ?? share.expires_at) : undefined });
    if (body.access_mode === "authenticated") share.expires_at = undefined;
    return HttpResponse.json({ share, share_url: `${window.location.origin}/portal/view/${share.token}` });
  }),
  http.delete(`${BASE}/assets/:id/link`, async ({ params }) => {
    const own = held(params.id);
    if (!own) return undefined;
    await delay(400);
    for (const s of own) if (!s.shared_with_email && !s.shared_with_persona && !s.posted_to) s.revoked = true;
    return new HttpResponse(null, { status: 204 });
  }),
  http.patch(`${BASE}/shares/:id`, async ({ params, request }) => {
    const share = Object.values(shares).flat().find((s) => s.id === params.id);
    if (!share) return undefined;
    await delay(400);
    Object.assign(share, await request.json());
    return HttpResponse.json(share);
  }),
  http.delete(`${BASE}/shares/:id`, async ({ params }) => {
    const share = Object.values(shares).flat().find((s) => s.id === params.id);
    if (!share) return undefined;
    await delay(400);
    share.revoked = true;
    return HttpResponse.json({ status: "revoked" });
  }),
  http.get(`${BASE}/access-requests`, ({ request }) => {
    const id = new URL(request.url).searchParams.get("target_id") ?? "";
    return id.startsWith("gs-") ? HttpResponse.json({ requests: asks.filter((a) => a.target_id === id && a.status === "pending") }) : undefined;
  }),
  http.post(`${BASE}/access-requests/:id/:answer`, async ({ params, request }) => {
    const ask = asks.find((a) => a.id === params.id);
    if (!ask) return undefined;
    ask.status = params.answer === "approve" ? "approved" : "declined";
    if (params.answer === "approve") held(ask.target_id)?.push(person(ask.requester_email, (await request.json()) as Partial<Share>));
    return HttpResponse.json(ask);
  }),
];
