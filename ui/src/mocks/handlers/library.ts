import { http, HttpResponse } from "msw";
import type { LibraryItem } from "@/api/portal/hooks/library";
import { mockAssets } from "../data/assets";
import { assetNamed, factsFor } from "../data/assetStore";
import { collectionFacts, collectionNamed } from "../data/collectionStore";
import { mockCollections } from "../data/collections";
import { starView, viewEntry } from "./views";

// A person's library (#2504, #2509) for the demo and the screenshots: recents
// and favorites over the mock assets and collections. Stars change the lists for
// the life of the page.

const PORTAL_BASE = "/api/v1/portal";
const ME = "sarah.chen@example.com";
const OWNERS: Record<string, string> = { "ast-002": "lisa.chang@example.com", "ast-004": "marcus.johnson@example.com", "ast-007": "david.park@example.com" };
const DAY = 24 * 60 * 60 * 1000;
const ago = (ms: number) => new Date(Date.now() - ms).toISOString();

function item(kind: "asset" | "collection" | "view", id: string, at: string): LibraryItem | null {
  if (kind === "view") {
    const v = viewEntry(id);
    return v ? { kind, id, at, ...v } : null;
  }
  if (kind === "collection") {
    const c = mockCollections.find((x) => x.id === id);
    return c ? { kind, id, name: c.name, owner_email: ME, at, updated_at: c.updated_at, assets: c.sections?.reduce((n, s) => n + s.items.length, 0) ?? 0 } : null;
  }
  const a = mockAssets.find((x) => x.id === id);
  return a ? { kind, id, name: a.name, content_type: a.content_type, owner_email: OWNERS[id] ?? ME, at, updated_at: a.updated_at } : null;
}

const recents = (): LibraryItem[] =>
  [
    item("asset", "ast-001", ago(4 * 60 * 1000)),
    item("asset", "ast-002", ago(60 * 60 * 1000)),
    item("collection", "col-001", ago(DAY)),
    item("asset", "ast-003", ago(2 * DAY)),
    item("view", "view-001", ago(3 * DAY)),
    ...["ast-004", "ast-005", "ast-006", "ast-007", "ast-008"].map((id, i) => item("asset", id, ago((4 + i) * DAY))),
  ].filter((x): x is LibraryItem => x !== null);

let favorites: LibraryItem[] = [
  item("asset", "ast-001", ago(3 * DAY)),
  item("asset", "ast-004", ago(5 * DAY)),
  item("collection", "col-001", ago(6 * DAY)),
  item("view", "view-001", ago(7 * DAY)),
  ...["ast-002", "ast-003", "ast-005", "ast-006", "ast-007", "ast-008"].map((id, i) => item("asset", id, ago((8 + i) * DAY))),
].filter((x): x is LibraryItem => x !== null);

/** The lists say of each row whether it is starred. */
function star(kind: string, id: string, on: boolean) {
  const [asset, collection] = [assetNamed(id), collectionNamed(id)];
  if (kind === "asset" && asset) factsFor(asset).starred = on;
  if (kind === "collection" && collection) collectionFacts(collection).starred = on;
  if (kind === "view") starView(id, on);
}

export const libraryHandlers = [
  http.get(`${PORTAL_BASE}/recents`, ({ request }) => HttpResponse.json({ items: recents().slice(0, Number(new URL(request.url).searchParams.get("limit") ?? 50)) })),
  http.post(`${PORTAL_BASE}/recents`, () => new HttpResponse(null, { status: 204 })),
  http.get(`${PORTAL_BASE}/favorites`, () => HttpResponse.json({ items: favorites })),
  http.put(`${PORTAL_BASE}/favorites/:kind/:id`, ({ params }) => {
    const entry = item(params.kind as "asset" | "collection" | "view", String(params.id), new Date().toISOString());
    star(String(params.kind), String(params.id), true);
    if (entry && !favorites.some((f) => f.kind === entry.kind && f.id === entry.id)) favorites = [entry, ...favorites];
    return new HttpResponse(null, { status: 204 });
  }),
  http.delete(`${PORTAL_BASE}/favorites/:kind/:id`, ({ params }) => {
    star(String(params.kind), String(params.id), false);
    favorites = favorites.filter((f) => !(f.kind === params.kind && f.id === params.id));
    return new HttpResponse(null, { status: 204 });
  }),
];
