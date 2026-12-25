import { http, HttpResponse } from "msw";

import type { ChangedFile, ReleaseMove, ReleaseRow } from "@/api/sites/releases";
import { changesOf, drawing, redirectsOf, type MockFile } from "../../data/siteFilesOf";
import { ago, manages, openEnvironments, releaseOf, type MockRelease, type MockSite } from "../../data/siteStore";
import { mockList, mockPlace, type MockList } from "../../serverList";
import { problem } from "../answers";
import { forSite, search, SITES_BASE } from "./about";

// The releases of a site and one of them (#3391, #3392).

const sizeOf = (files: Record<string, MockFile>) => Object.values(files).reduce((n, f) => n + f.size, 0);
const seen = (s: MockSite) => new Set(openEnvironments(s).map((e) => e.name));

function changesIn(s: MockSite, r: MockRelease) {
  const before = r.base ? releaseOf(s, r.base) : undefined;
  if (!before) return undefined;
  const list = changesOf(before.files, r.files);
  const count = (kind: string) => list.filter((c) => c.change === kind).length;
  return { added: count("added"), changed: count("changed"), removed: count("deleted"), size_change: sizeOf(r.files) - sizeOf(before.files) };
}

export function releaseRow(s: MockSite, r: MockRelease): ReleaseRow {
  const envs = openEnvironments(s);
  const was = (name: string) => s.moves.some((m) => m.environment === name && m.to === r.number);
  const online = envs.filter((e) => e.release === r.number).map((e) => e.name);
  const been = envs.filter((e) => was(e.name)).map((e) => e.name);
  const dev = s.environments[0]!;
  const leaving = !r.deleted && !online.length && !been.some((n) => n !== dev.name) && dev.release - r.number > 14;
  return {
    number: r.number, note: r.note, created_by: r.by, created_at: r.at, by_agent: r.byAgent, changes: changesIn(s, r), files: Object.keys(r.files).length, bytes: sizeOf(r.files), base: r.base, origin: manages(s) ? r.origin : undefined, served_in: online, kept_by: r.deleted ? [] : been,
    leaving: leaving ? { at: ago(-14 * 60), environment: manages(s) ? "dev" : undefined, keeps: 50 } : undefined, deleted: r.deleted, pictures: r.deleted ? [] : been,
  };
}

const LIST: MockList<ReleaseRow> = {
  text: (r) => [String(r.number), r.note, r.created_by, r.match],
  filters: { environment: (r) => [...new Set([...r.served_in, ...r.kept_by])], person: (r) => [r.created_by], state: (r) => [r.deleted ? "deleted" : r.leaving ? "leaving" : "kept"] },
  sorts: { number: (a, b) => a.number - b.number },
  order: (a, b) => b.number - a.number,
  id: (r) => String(r.number),
};
/** Somebody who does not manage the site sees the releases of the environments they can open. */
const rowsOf = (s: MockSite) => s.releases.filter((r) => manages(s) || s.moves.some((m) => m.to === r.number && seen(s).has(m.environment))).map((r) => releaseRow(s, r));

/** The rows with the file of each that has the words searched for in its name. */
function searched(s: MockSite, request: Request): ReleaseRow[] {
  const q = search(request).get("q")?.trim().toLowerCase();
  if (!q || !manages(s)) return rowsOf(s);
  const written = (r: MockRelease) => changesOf((r.base && releaseOf(s, r.base)?.files) || {}, r.files).filter((c) => c.change !== "deleted").map((c) => c.path).sort();
  return rowsOf(s).map((row) => ({ ...row, match: written(releaseOf(s, row.number)!).find((p) => p.toLowerCase().includes(q)) }));
}

const CHANGES: MockList<ChangedFile> = { text: (c) => [c.path], filters: { change: (c) => [c.change] }, sorts: { path: (a, b) => a.path.localeCompare(b.path) }, order: (a, b) => a.path.localeCompare(b.path) };
const FILES: MockList<{ path: string; size: number; content_type: string }> = { text: (f) => [f.path], filters: {}, sorts: { path: (a, b) => a.path.localeCompare(b.path), size: (a, b) => a.size - b.size }, order: (a, b) => a.path.localeCompare(b.path) };
const REDIRECTS: MockList<{ from: string; to: string; status: number }> = { text: (r) => [r.from, r.to], filters: {}, sorts: {}, order: () => 0 };

/** The release of the address, unless its files are deleted. */
const withRelease = (handle: (s: MockSite, r: MockRelease, request: Request) => Response | Promise<Response>, deleted = false) =>
  forSite("open", (s, request, { number }) => {
    const r = releaseOf(s, Number(number));
    if (!r) return problem(404, "there is no such release");
    return r.deleted && !deleted ? problem(422, "The files of this release were deleted, so it cannot be shown any more.") : handle(s, r, request);
  });

export function diffOf(before: string | undefined, after: string | undefined): string {
  const [a, b] = [(before ?? "").split("\n"), (after ?? "").split("\n")];
  let from = 0;
  while (from < a.length && from < b.length && a[from] === b[from]) from++;
  let end = 0;
  while (end < a.length - from && end < b.length - from && a[a.length - 1 - end] === b[b.length - 1 - end]) end++;
  const start = Math.max(0, from - 3);
  const tail = Math.min(end, 3);
  const old = a.slice(from, a.length - end);
  const now = b.slice(from, b.length - end);
  if (!old.length && !now.length) return "";
  const body = [...a.slice(start, from).map((l) => ` ${l}`), ...old.map((l) => `-${l}`), ...now.map((l) => `+${l}`), ...a.slice(a.length - end, a.length - end + tail).map((l) => ` ${l}`)];
  return [`--- a`, `+++ b`, `@@ -${start + 1},${from - start + old.length + tail} +${start + 1},${from - start + now.length + tail} @@`, ...body].join("\n");
}

const svg = (n: number) => new HttpResponse(drawing(n), { headers: { "Content-Type": "image/svg+xml" } });

export const siteReleaseHandlers = [
  http.get(`${SITES_BASE}/:site/releases/list`, forSite("open", (s, request) => {
    const rows = searched(s, request);
    return mockList(request, rows, LIST, { online: rows.filter((r) => r.served_in.length > 0).sort(LIST.order) });
  })),
  http.get(`${SITES_BASE}/:site/releases/:number/facts`, withRelease((s, r, request) => HttpResponse.json({ ...releaseRow(s, r), place: mockPlace(request, rowsOf(s), LIST, String(r.number)) }), true)),
  http.get(`${SITES_BASE}/:site/releases/:number/picture`, withRelease((_, r) => svg(r.number))),
  http.get(`${SITES_BASE}/:site/releases/:number/changes/list`, withRelease((s, r, request) => {
    const from = Number(search(request).get("from") ?? (r.base || r.number - 1));
    const before = releaseOf(s, from);
    if (before?.deleted) return problem(422, `The files of release ${from} were deleted, so the two cannot be compared.`);
    const changes: ChangedFile[] = changesOf(before?.files ?? {}, r.files).map((c) => ({ path: c.path, change: c.change, content_type: (r.files[c.path] ?? before?.files[c.path])?.type, size: r.files[c.path]?.size ?? 0, size_before: before?.files[c.path]?.size }));
    const [was, now] = [redirectsOf(before?.files ?? {}), redirectsOf(r.files)];
    const missing = (list: typeof was, other: typeof was) => list.filter((x) => !other.some((o) => o.from === x.from && o.to === x.to)).length;
    return mockList(request, changes, CHANGES, { from, to: r.number, redirects_added: missing(now, was), redirects_removed: missing(was, now) });
  })),
  http.get(`${SITES_BASE}/:site/releases/:number/files/list`, withRelease((_, r, request) => mockList(request, Object.entries(r.files).map(([path, f]) => ({ path, size: f.size, content_type: f.type })), FILES))),
  http.get(`${SITES_BASE}/:site/releases/:number/redirects/list`, withRelease((_, r, request) => mockList(request, redirectsOf(r.files), REDIRECTS))),
  http.get(`${SITES_BASE}/:site/releases/:number/gone`, withRelease((s, _, request) => {
    const path = search(request).get("path") ?? "";
    const last = [...s.releases].reverse().find((x) => !x.deleted && x.files[path]);
    const after = last && releaseOf(s, last.number + 1);
    return HttpResponse.json({ path, last_in: last?.number ?? 0, ...(after && { deleted_in: after.number, deleted_by: after.by, deleted_at: after.at }) });
  })),
  http.get(`${SITES_BASE}/:site/releases/:number/download`, withRelease(() => new HttpResponse("PK", { headers: { "Content-Type": "application/zip" } }))),
  http.post(`${SITES_BASE}/:site/releases/:number/export`, withRelease(async (s, r, request) => {
    const b = (await request.json()) as { path?: string; filename?: string };
    const filename = b.filename || `${s.name}-release-${r.number}.zip`;
    return HttpResponse.json({ files: Object.keys(r.files).length, bytes: sizeOf(r.files), release: r.number, site: s.name, left_out: s.folders.some((f) => f.content) ? { pages: 31, content_folders: s.folders.filter((f) => f.content).map((f) => f.folder) } : undefined, resource: { resource_id: "res-001", filename, path: b.path ?? "", scope: "user", size_bytes: sizeOf(r.files), created: true } });
  })),
  http.get(`${SITES_BASE}/:site/releases/:number`, withRelease((s, r) => {
    const deployments: ReleaseMove[] = s.moves.filter((m) => (m.to === r.number || m.from === r.number) && seen(s).has(m.environment)).reverse().map((m) => ({ environment: m.environment, from_release: m.from, to_release: m.to, action: m.action, actor: m.by, created_at: m.at, decided_by: m.byAgent ? "approval" : undefined }));
    return HttpResponse.json({ ...releaseRow(s, r), deployments, warnings: manages(s) && r.number % 6 === 0 ? [{ file: "news/holidays.html", line: 12, message: "the picture img/holidays.jpg has no description" }] : [] });
  }, true)),
  http.get(`${SITES_BASE}/:site/file/diff`, forSite("manage", (s, request) => {
    const q = search(request);
    const path = q.get("path") ?? "";
    const [a, b] = [releaseOf(s, Number(q.get("from") ?? 0)), releaseOf(s, Number(q.get("to") ?? 0))];
    return HttpResponse.json({ path, from: a?.number ?? 0, to: b?.number ?? 0, diff: diffOf(a?.files[path]?.text, b?.files[path]?.text) });
  })),
  http.get(`${SITES_BASE}/:site/file/content`, forSite("open", (s, request) => {
    const q = search(request);
    const path = q.get("path") ?? "";
    const r = releaseOf(s, Number(q.get("release") || s.environments[0]!.release));
    const f = r?.files[path];
    if (!f) return problem(404, "This file is not in the release.");
    if (f.text !== undefined) return new HttpResponse(f.text, { headers: { "Content-Type": f.type } });
    return f.type.startsWith("image/") ? svg(parseInt(f.sha.slice(0, 4), 16) || r!.number) : new HttpResponse(new Uint8Array(64), { headers: { "Content-Type": f.type } });
  })),
];
