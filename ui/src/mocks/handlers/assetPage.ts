import { http, HttpResponse, type DefaultBodyType, type StrictRequest } from "msw";

import type { Asset } from "@/api/portal/types";
import { addVersion, textOfAsset, textOfVersion, versionsOfAsset } from "../data/assetHistory";
import { rewriteRefs } from "../data/assetRefs";
import { allAssets, ago, assetNamed, factsFor, ME, ownerOf, sharedPermissions } from "../data/assetStore";
import { pdfFixtureBytes } from "../data/pdfFixture";
import { resourceImageBytes } from "../data/resourceImages";
import { mockCollections } from "../data/collections";
import { problem, stale } from "./answers";

// One asset (#3363 to #3365): read and changed by its people, and through
// routes of their own by administrators.

const PORTAL = "/api/v1/portal/assets";
const ADMIN = "/api/v1/admin/assets";
const HELD = 20;
const USUAL = 100;
const LENA = "marcus.johnson@example.com";

const gone = () => problem(404, "asset not found");

/** An asset read carries only the newest of what it was made from. */
function read(a: Asset) {
  const captures = a.provenance?.captures ?? [];
  const asset = { ...a, owner_email: ownerOf(a), collections: factsFor(a).collections };
  return captures.length <= HELD ? asset : { ...asset, provenance: { ...a.provenance, captures: captures.slice(-HELD), captures_total: captures.length } };
}

function provenance(a: Asset, request: Request) {
  const asked = new URL(request.url).searchParams;
  const offset = Math.max(Number(asked.get("offset") ?? 0), 0);
  const limit = Math.min(Math.max(Number(asked.get("limit") ?? 20), 1), 100);
  const captures = [...(a.provenance?.captures ?? [])].reverse();
  return { captures: captures.slice(offset, offset + limit), total: captures.length, offset, limit };
}

const BYTES: Record<string, () => Uint8Array | undefined> = { "application/pdf": () => pdfFixtureBytes(), "image/png": () => resourceImageBytes("res-033") };

const asType = (a: Asset, text: string) => new HttpResponse((BYTES[a.content_type]?.() as BodyInit | undefined) ?? rewriteRefs(a.id, text), { headers: { "Content-Type": a.content_type } });

/** The reason comes as plain Latin letters, or spelled out. */
const reason = (header: string | null) => (header?.startsWith("UTF-8''") ? decodeURIComponent(header.slice(7)) : (header ?? ""));

async function saveText(a: Asset, request: StrictRequest<DefaultBodyType>) {
  const refused = stale(request, a.current_version, LENA);
  if (refused) return refused;
  addVersion(a, await request.text(), { by: ME, why: reason(request.headers.get("X-Change-Summary")) });
  return HttpResponse.json({ status: "updated" });
}

async function change(a: Asset, request: StrictRequest<DefaultBodyType>) {
  const refused = stale(request, a.updated_at, LENA);
  if (refused) return refused;
  const { max_versions, ...sent } = (await request.json()) as Partial<Asset> & { max_versions?: number | null };
  Object.assign(a, sent, { updated_at: ago(0) });
  // Left out it stays, null is the usual number again.
  if (max_versions !== undefined) a.max_versions = max_versions ?? undefined;
  return HttpResponse.json(a);
}

function goBack(a: Asset, version: number) {
  if (!versionsOfAsset(a).some((v) => v.version === version)) return problem(404, "version not found");
  addVersion(a, textOfVersion(a, version), { by: ME, why: `Went back to version ${version}` });
  return HttpResponse.json({ version: a.current_version });
}

function wouldDelete(a: Asset, asked: string | null) {
  const keep = asked === null ? USUAL : Number(asked);
  return HttpResponse.json({ keep, deletes: keep === 0 ? 0 : Math.max(0, versionsOfAsset(a).length + 1 - keep) });
}

/** The items that name an asset. The first asset is used by one of every kind. */
/** The assets that the text of one links to. */
const linksOf = (a: Asset) => Array.from(textOfAsset(a).matchAll(/mcp:asset:([\w-]+)/g), ([, id]) => id!);
const linked = (a: Asset) => ({ kind: "asset", id: a.id, name: a.name, href: `/portal/assets/${a.id}` });

function usedBy(a: Asset) {
  const collections = mockCollections.filter((c) => c.sections?.some((s) => s.items.some((x) => x.asset_id === a.id))).map((c) => ({ kind: "collection", id: c.id, name: c.name, href: `/portal/collections/${c.id}` }));
  const many = a.id === "ast-001" ? [
    { kind: "site", id: "site-stores", name: "Store handbook", href: "/portal/sites/site-stores" },
    { kind: "automation", id: "script-001", name: "Weekly report", href: "/portal/automations/script-001" },
    { kind: "knowledge_page", id: "kp-001", name: "How sales are counted", href: "/portal/knowledge/pages/kp-001" },
    { kind: "asset", id: "ast-004", name: allAssets.find((x) => x.id === "ast-004")?.name ?? "Summary", href: "/portal/assets/ast-004" },
  ] : [];
  const linking = allAssets.filter((x) => linksOf(x).includes(a.id)).map(linked);
  const data = [...collections, ...many, ...linking];
  const uses = allAssets.filter((x) => linksOf(a).includes(x.id)).map(linked);
  const hidden = a.id === "ast-001" ? 2 : 0;
  return { used_by: { data, total: data.length + hidden, hidden }, uses: { data: uses, total: uses.length, hidden: 0 } };
}

let copies = 0;
async function copy(a: Asset, request: Request) {
  const { name = `Copy of ${a.name}` } = (await request.json().catch(() => ({}))) as { name?: string };
  const made: Asset = { ...structuredClone(a), id: `ast-copy-${++copies}`, name, owner_email: ME, current_version: 1, created_at: ago(0), updated_at: ago(0), status: undefined, verification: undefined, published_version: undefined };
  allAssets.unshift(made);
  return HttpResponse.json(made, { status: 201 });
}

type Answer = (asset: Asset, request: StrictRequest<DefaultBodyType>, params: Record<string, string | readonly string[] | undefined>) => Response | Promise<Response>;

/** The routes that both have. */
const BOTH: ["get" | "put" | "post" | "delete", string, Answer][] = [
  ["get", "/provenance", (a, request) => HttpResponse.json(provenance(a, request))],
  ["get", "/content", (a) => asType(a, textOfAsset(a))],
  ["put", "/content", saveText],
  ["get", "/versions", (a) => HttpResponse.json({ data: versionsOfAsset(a), total: versionsOfAsset(a).length, limit: 200, offset: 0 })],
  ["get", "/versions/:version/content", (a, _, { version }) => asType(a, textOfVersion(a, Number(version)))],
  ["post", "/versions/:version/revert", (a, _, { version }) => goBack(a, Number(version))],
  ["put", "", change],
  ["delete", "", (a) => { a.deleted_at = ago(0); return new HttpResponse(null, { status: 204 }); }],
];

const route = (base: string, [verb, path, answer]: (typeof BOTH)[number]) =>
  http[verb](`${base}/:id${path}`, ({ params, request }) => {
    const a = assetNamed(String(params.id));
    return a ? answer(a, request, params) : gone();
  });

const OWN: typeof BOTH = [
  ["get", "", (a) => {
    const permission = sharedPermissions.get(a.id);
    return HttpResponse.json({ ...read(a), is_owner: permission === undefined, ...(permission && { share_permission: permission }) });
  }],
  ["get", "/versions/keep-preview", (a, request) => wouldDelete(a, new URL(request.url).searchParams.get("keep"))],
  ["get", "/uses", (a) => HttpResponse.json(usedBy(a))],
  ["post", "/copy", copy],
];

export const assetPageHandlers = [
  ...[...BOTH, ...OWN].map((r) => route(PORTAL, r)),
  ...[...BOTH, ["get", "", (a: Asset) => HttpResponse.json({ ...read(a), owner_email: a.owner_email })] as (typeof BOTH)[number]].map((r) => route(ADMIN, r)),
];
