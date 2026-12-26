import { http, HttpResponse } from "msw";

import type { AssetGroup } from "@/api/portal/hooks/duplicateGroups";
import type { TrashKind, TrashRow } from "@/api/portal/hooks/trash";
import { ago, allAssets, assetNamed, factsFor, ME, ownerOf, PEOPLE } from "../data/assetStore";
import { allCollections, collectionNamed, collectionOwner, itemsOf } from "../data/collectionStore";
import { allFiles, trashed } from "../data/fileStore";
import { mockList, type MockList } from "../serverList";
import { bulkAnswer, problem } from "./answers";

// Possible duplicates (#3356) and Trash (#3357).

const PORTAL = "/api/v1/portal";
const DAY = 86_400_000;
const KEPT = 30;

const denied = (request: Request) => new URL(request.url).searchParams.get("everyone") === "true" && globalThis.localStorage?.getItem("mock-persona") === "analyst";
const NO = () => problem(403, "this list is for administrators");
const everyoneIn = (request: Request) => new URL(request.url).searchParams.get("everyone") === "true";

/** The groups, by the assets in them. */
const GROUPS: [similarity: number, ids: string[]][] = [
  // Every eighth generated asset is about the same subject.
  ...Array.from({ length: 24 }, (_, i): [number, string[]] => [98 - i, Array.from({ length: i === 2 ? 14 : 2 + ((i + 1) % 3) }, (__, j) => `gen-${String(1 + ((i + j * 8) % 120)).padStart(3, "0")}`)]),
];
const digestOf = (i: number) => (i + 10).toString(16).padStart(64, "a");
const dismissed = new Set<string>([digestOf(5)]);

const groups = (everyone: boolean): AssetGroup[] =>
  GROUPS.flatMap(([similarity, ids], i) => {
    const members = [...new Set(ids)].flatMap((id) => {
      const a = assetNamed(id);
      if (!a || a.status?.value === "deprecated" || (!everyone && !factsFor(a).mine)) return [];
      return [{ id, name: a.name, owner_email: ownerOf(a), version: a.current_version, updated_at: a.updated_at, status: a.status?.value, opens: factsFor(a).opens, verified: Boolean(a.verification) }];
    });
    return members.length > 1 ? [{ digest: digestOf(i), similarity, members }] : [];
  });

function groupPage(request: Request) {
  const asked = new URL(request.url).searchParams;
  const all = groups(everyoneIn(request));
  const off = all.filter((g) => dismissed.has(g.digest));
  const shown = asked.get("dismissed") === "true" ? off : all.filter((g) => !dismissed.has(g.digest));
  const [page, per] = [Number(asked.get("page") ?? 1), Number(asked.get("per_page") ?? 20)];
  return HttpResponse.json({ groups: shown.slice((page - 1) * per, page * per), total: shown.length, members: shown.reduce((n, g) => n + g.members.length, 0), dismissed: off.length, assets: 139, compared: everyoneIn(request) ? 120 : 139, page, per_page: per });
}

const SEEDS: [TrashKind, string, string | undefined, number][] = [
  ["asset", "Old pricing model", "text/html", 2],
  ["collection", "Old photos", undefined, 2],
  ["asset", "Support trend draft", "text/markdown", 5],
  ["resource", "Lease of the old store", "application/pdf", 6],
  ["view", "Reports of last spring", undefined, 7],
  ["asset", "Front of Harbor Street", "image/png", 12],
  ["collection", "Weekly pack of 2025", undefined, 13],
  ["asset", "Delivery times, Harbor Street, July 2026", "text/csv", 24],
  ["asset", "Everything that was counted, sold, returned and moved between all the stores of the North and the South in the second half of the year, before the move", "text/csv", 26],
  ["asset", "Price changes, South, week 22 of 2026", "text/markdown", 29.6],
];
const seeded = (kind: TrashKind, name: string, content_type: string | undefined, days: number, i: number): TrashRow => ({
  kind, name, content_type,
  id: `${kind}-trash-${i + 1}`,
  owner_email: i % 7 === 6 ? PEOPLE[1]! : ME,
  // The server leaves the field out where nobody recorded it.
  ...(i !== 4 && { deleted_by: i % 4 === 3 ? PEOPLE[i % PEOPLE.length]! : ME }),
  deleted_at: ago(days * DAY),
  purge_at: ago((days - KEPT) * DAY),
  days_left: Math.floor(KEPT - days),
  may_restore: true,
  ...(kind === "collection" && { assets: i === 1 ? 8 : 52 }),
  ...(content_type && { size_bytes: 18_000 * (1 + i * 3), versions: 1 + (i % 6), links: i % 3 }),
  ...(kind === "resource" && { place: { scope: "user", path: "Contracts", filename: "lease-old-store.pdf" } }),
});
const MORE: [TrashKind, string, string | undefined, number][] = Array.from({ length: 50 }, (_, i) => ["asset", `Stock count, North, week ${52 - i} of 2025`, i % 2 ? "text/csv" : "application/pdf", 8 + i * 0.3]);

let trash: TrashRow[] = [...SEEDS, ...MORE].map(([kind, name, type, days], i) => seeded(kind, name, type, days, i));

/** What was deleted in this session, beside what was there before. */
function inTrash(): TrashRow[] {
  const fresh = (kind: TrashKind, x: { id: string; name: string; deleted_at?: string }, more: Partial<TrashRow>): TrashRow => ({ kind, id: x.id, name: x.name, deleted_by: ME, deleted_at: x.deleted_at!, purge_at: new Date(new Date(x.deleted_at!).getTime() + KEPT * DAY).toISOString(), days_left: KEPT, may_restore: true, ...more });
  return [
    ...allAssets.filter((a) => a.deleted_at).map((a) => fresh("asset", a, { content_type: a.content_type, size_bytes: a.size_bytes, versions: a.current_version, links: 0, owner_email: ME })),
    ...allCollections.filter((c) => c.deleted_at).map((c) => fresh("collection", c, { assets: itemsOf(c).length, owner_email: collectionOwner(c) })),
    ...allFiles.filter((r) => trashed.has(r.id)).map((r) => fresh("resource", { id: r.id, name: r.display_name, deleted_at: new Date().toISOString() }, { content_type: r.mime_type, size_bytes: r.size_bytes, owner_email: r.uploader_email, place: { scope: r.scope, scope_id: r.scope_id, path: r.path, filename: r.filename } })),
    ...trash,
  ];
}

const by = (value: (r: TrashRow) => string | number) => (a: TrashRow, b: TrashRow) => (value(a) < value(b) ? -1 : value(a) > value(b) ? 1 : 0);
const trashList: MockList<TrashRow> = {
  text: (r) => [r.name, r.owner_email, r.deleted_by],
  filters: { kind: (r) => [r.kind], owner: (r) => [r.owner_email], deleted_by: (r) => [r.deleted_by], left: (r) => (r.days_left <= 7 ? ["7d"] : []) },
  sorts: { name: by((r) => r.name), kind: by((r) => r.kind), owner: by((r) => r.owner_email ?? ""), deleted_by: by((r) => r.deleted_by ?? ""), deleted: by((r) => r.deleted_at), left: by((r) => r.deleted_at), size: by((r) => r.size_bytes ?? 0) },
  order: (a, b) => b.deleted_at.localeCompare(a.deleted_at),
};

/** Takes one thing out of Trash, back to where it was when it is restored. */
function takeOut(name: string, restored: boolean): string | undefined {
  const [kind, id] = name.split(":") as [TrashKind, string];
  if (!inTrash().some((r) => r.kind === kind && r.id === id)) return "the item is no longer in Trash";
  if (kind === "resource") {
    trashed.delete(id);
    const at = allFiles.findIndex((r) => r.id === id);
    if (!restored && at >= 0) allFiles.splice(at, 1);
  }
  const live = kind === "asset" ? allAssets.find((a) => a.id === id) : kind === "collection" ? allCollections.find((c) => c.id === id) : undefined;
  if (live && restored) delete live.deleted_at;
  else if (live) (kind === "asset" ? allAssets : allCollections).splice((kind === "asset" ? allAssets : allCollections as { id: string }[]).findIndex((x) => x.id === id), 1);
  trash = trash.filter((t) => !(t.kind === kind && t.id === id));
  return undefined;
}

const TEXT: Record<string, string> = {
  "text/html": "<!doctype html><title>Old pricing model</title><h1>Old pricing model</h1><p>Prices before the spring sale.</p>",
  "text/csv": "Store,Week of,Minutes late\nHarbor Street,2026-07-06,12\nOld Mill,2026-07-06,4\nSouth,2026-07-13,31\n",
  "text/markdown": "# Support trend\n\nFewer calls about returns since the new form.\n",
};

export const tidyListHandlers = [
  http.get(`${PORTAL}/duplicates/list`, ({ request }) => (denied(request) ? NO() : groupPage(request))),
  http.get(`${PORTAL}/duplicates/effect`, ({ request }) => {
    const ids = new URL(request.url).searchParams.getAll("id");
    return HttpResponse.json({ people: ids.length > 1 ? 4 : 1, everyone: false, links: ids.length > 1 ? 2 : 0 });
  }),
  http.post(`${PORTAL}/duplicates/dismissals`, async ({ request }) => {
    dismissed.add(((await request.json()) as { digest: string }).digest);
    return new HttpResponse(null, { status: 204 });
  }),
  http.delete(`${PORTAL}/duplicates/dismissals/:digest`, ({ params }) => {
    dismissed.delete(String(params.digest));
    return new HttpResponse(null, { status: 204 });
  }),
  http.get(`${PORTAL}/trash/list`, ({ request }) => {
    if (denied(request)) return NO();
    const all = everyoneIn(request) ? inTrash() : inTrash().filter((r) => r.owner_email === ME);
    return mockList(request, all, trashList, { retention_days: KEPT });
  }),
  http.post(`${PORTAL}/trash/bulk`, async ({ request }) => {
    const sent = (await request.json()) as { action: string; ids: string[] };
    return bulkAnswer(sent, (id) => takeOut(id, sent.action === "restore"));
  }),
  http.post(`${PORTAL}/trash/empty`, () => {
    const mine = inTrash().filter((r) => r.owner_email === ME);
    mine.forEach((r) => takeOut(`${r.kind}:${r.id}`, false));
    return HttpResponse.json({ removed: mine.length, skipped: [], left: 0 });
  }),
  http.post(`${PORTAL}/trash/:kind/:id/restore`, ({ params }) => {
    const refused = takeOut(`${String(params.kind)}:${String(params.id)}`, true);
    return refused ? problem(404, refused) : HttpResponse.json({ status: "restored" });
  }),
  http.get(`${PORTAL}/trash/collection/:id/assets`, ({ params }) => {
    const row = inTrash().find((r) => r.id === params.id);
    const live = collectionNamed(String(params.id));
    if (live) return problem(404, "not in Trash");
    const n = Math.min(row?.assets ?? 0, 20);
    return HttpResponse.json({ items: allAssets.slice(0, n).map(({ id, name, content_type }) => ({ id, name, content_type })), total: row?.assets ?? 0, hidden: 0 });
  }),
  http.get(`${PORTAL}/trash/:kind/:id/content`, ({ params }) => {
    const row = inTrash().find((r) => r.kind === params.kind && r.id === params.id);
    if (!row) return problem(404, "not in Trash");
    const type = row.content_type ?? "text/plain";
    return new HttpResponse(TEXT[type] ?? "", { headers: { "Content-Type": type } });
  }),
];
