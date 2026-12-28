import { http, HttpResponse } from "msw";
import type { LibraryItem, LibraryKind } from "@/api/portal/hooks/library";
import { findApp } from "../data/apps";
import { mockAssets } from "../data/assets";
import { assetNamed, factsFor } from "../data/assetStore";
import { collectionFacts, collectionNamed } from "../data/collectionStore";
import { findAutomation, listed } from "../data/automations/store";
import { mockCollections } from "../data/collections";
import { fileNamed, rowOfFile } from "../data/fileStore";
import { mockKnowledgePages } from "../data/knowledgePages";
import { store as projects } from "../data/projectStore";
import { mockPromptStore } from "../data/promptStore";
import { addressOf, findSite } from "../data/siteStore";
import { problem } from "./answers";
import { starView, viewEntry } from "./views";

// A person's library (#2504, #2509, #3654) for the demo and the screenshots:
// recents and favorites over what each section of the mock portal has. Stars
// change the lists for the life of the page.

const PORTAL_BASE = "/api/v1/portal";
const ME = "sarah.chen@example.com";
const OWNERS: Record<string, string> = { "ast-002": "lisa.chang@example.com", "ast-004": "marcus.johnson@example.com", "ast-007": "david.park@example.com" };
const DAY = 24 * 60 * 60 * 1000;
const ago = (ms: number) => new Date(Date.now() - ms).toISOString();

type Known = Omit<LibraryItem, "kind" | "id" | "at">;

/** What the lists say of one item, by its kind. */
const KNOWN: Record<LibraryKind, (id: string) => Known | undefined> = {
  view: (id) => viewEntry(id) ?? undefined,
  collection: (id) => {
    const c = mockCollections.find((x) => x.id === id);
    return c && { name: c.name, owner_email: ME, updated_at: c.updated_at, assets: c.sections?.reduce((n, s) => n + s.items.length, 0) ?? 0 };
  },
  asset: (id) => {
    const a = mockAssets.find((x) => x.id === id);
    return a && { name: a.name, content_type: a.content_type, owner_email: OWNERS[id] ?? ME, updated_at: a.updated_at };
  },
  project: (id) => {
    const p = projects.get(id);
    const lead = p?.members.find((m) => m.role === "lead");
    return p && { name: p.summary.name, updated_at: p.summary.updated_at, open_items: 14, late_items: 1, lead_email: lead?.email || undefined, lead_persona: lead?.persona || undefined };
  },
  page: (id) => {
    const p = mockKnowledgePages.find((x) => x.id === id);
    return p && { name: p.title, updated_at: p.updated_at, changed_by: p.updated_by };
  },
  file: (id) => {
    const r = fileNamed(id);
    if (!r) return undefined;
    const { name, library, library_name, path, size_bytes, uploader_email, updated_at } = rowOfFile(r);
    return { name, library, library_name, path, size_bytes, owner_email: uploader_email, updated_at };
  },
  prompt: (id) => {
    const p = mockPromptStore.prompts.find((x) => x.id === id);
    if (!p) return undefined;
    return { name: p.display_name || p.name, owner_email: p.owner, updated_at: p.updated_at, runs: p.runs, available_to: p.scope === "global" ? "everyone" : p.scope === "persona" ? "personas" : p.shared_by ? "shared" : "owner", personas: p.personas };
  },
  automation: (id) => {
    const a = findAutomation(id);
    if (!a) return undefined;
    const last = listed(a).last_run?.status;
    return { name: a.name, owner_email: a.owner, updated_at: a.updated_at, last_run: last === "failed" || last === "succeeded" ? last : undefined };
  },
  application: (name) => {
    const a = findApp(name)?.application;
    const env = a?.environments[a.environments.length - 1];
    return a && { name: a.name, owner_email: a.owner_email, updated_at: a.updated_at, environment: env?.name, release: env?.release };
  },
  site: (name) => {
    const s = findSite(name);
    return s && { name: s.name, owner_email: s.owner, address: addressOf(s, s.main) };
  },
};

function item(kind: LibraryKind, id: string, at: string): LibraryItem | null {
  const known = KNOWN[kind]?.(id);
  return known ? { kind, id, at, ...known } : null;
}

const listOf = (...of: [LibraryKind, string, number][]) => of.map(([kind, id, days]) => item(kind, id, ago(days * DAY))).filter((x): x is LibraryItem => x !== null);

const recents = (): LibraryItem[] =>
  listOf(
    ["asset", "ast-001", 4 / 1440], ["project", "prj_web", 20 / 1440], ["asset", "ast-002", 1 / 24], ["page", "kp-seed-1", 3 / 24], ["file", "res-001", 1], ["collection", "col-001", 1.1],
    ["automation", "script-001", 2], ["site", "marketing", 2.1], ["view", "view-001", 3], ["prompt", "prompt-006", 4], ["application", "stock-count", 5], ["asset", "ast-003", 6],
    ["asset", "ast-004", 7], ["asset", "ast-005", 8], ["asset", "ast-006", 9], ["asset", "ast-007", 10], ["asset", "ast-008", 11],
  );

let favorites: LibraryItem[] | undefined;
/** Made when it is first asked for: the other sections hold their items by then. */
const starred = (): LibraryItem[] =>
  (favorites ??= listOf(
    ["asset", "ast-001", 3], ["project", "prj_web", 4], ["asset", "ast-004", 5], ["collection", "col-001", 6], ["page", "kp-seed-1", 6.5], ["view", "view-001", 7], ["asset", "ast-002", 8],
    ["prompt", "prompt-006", 9], ["site", "marketing", 10], ["asset", "ast-003", 11], ["asset", "ast-005", 12], ["asset", "ast-006", 13], ["asset", "ast-007", 14], ["asset", "ast-008", 15],
  ));

/** The kinds, the order and the number that are asked for. */
function answer(request: Request, items: LibraryItem[]) {
  const asked = new URL(request.url).searchParams;
  const kinds = asked.getAll("kind");
  const left = items.filter((it) => kinds.length === 0 || kinds.includes(it.kind));
  if (asked.get("sort") === "name") left.sort((a, b) => a.name.localeCompare(b.name));
  return HttpResponse.json({ items: left.slice(0, Number(asked.get("limit") ?? 20)) });
}

/** The lists say of each row whether it is starred. */
function star(kind: string, id: string, on: boolean) {
  const [asset, collection] = [assetNamed(id), collectionNamed(id)];
  if (kind === "asset" && asset) factsFor(asset).starred = on;
  if (kind === "collection" && collection) collectionFacts(collection).starred = on;
  if (kind === "view") starView(id, on);
}

export const libraryHandlers = [
  http.get(`${PORTAL_BASE}/recents`, ({ request }) => answer(request, recents())),
  http.post(`${PORTAL_BASE}/recents`, () => new HttpResponse(null, { status: 204 })),
  http.get(`${PORTAL_BASE}/favorites`, ({ request }) => answer(request, starred())),
  http.get(`${PORTAL_BASE}/favorites/ids`, ({ request }) => {
    const kind = new URL(request.url).searchParams.get("kind");
    return HttpResponse.json({ ids: starred().flatMap((f) => (f.kind === kind ? [f.id] : [])) });
  }),
  http.put(`${PORTAL_BASE}/favorites/:kind/:id`, ({ params }) => {
    const [kind, id] = [String(params.kind) as LibraryKind, String(params.id)];
    if (kind === "file") return problem(400, "a file cannot be a favorite");
    const entry = item(kind, id, new Date().toISOString());
    if (!entry) return problem(404, "not found");
    star(kind, id, true);
    if (!starred().some((f) => f.kind === kind && f.id === id)) favorites = [entry, ...starred()];
    return new HttpResponse(null, { status: 204 });
  }),
  http.delete(`${PORTAL_BASE}/favorites/:kind/:id`, ({ params }) => {
    star(String(params.kind), String(params.id), false);
    favorites = starred().filter((f) => !(f.kind === params.kind && f.id === params.id));
    return new HttpResponse(null, { status: 204 });
  }),
];
