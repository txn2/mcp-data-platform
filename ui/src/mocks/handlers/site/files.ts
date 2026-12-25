import { http, HttpResponse } from "msw";

import type { FilePreview, FileUses, FoundFiles, MakingFailure, Saved, SiteFile } from "@/api/sites/files";
import { addressOfPage, dataFile, isPage, textFile, titleOf, typeOf, withRedirects, type MockFile } from "../../data/siteFilesOf";
import { manages, publish, releaseOf, remember, type MockSite } from "../../data/siteStore";
import { mockUndo } from "../shared";
import { problem } from "../answers";
import { changedSince, forSite, search, SITES_BASE } from "./about";

// The files of dev: folders, search, and what changes them (#3388, #3389).

type Files = Record<string, MockFile>;
const release = (s: MockSite) => releaseOf(s, s.environments[0]!.release);
const filesNow = (s: MockSite): Files => release(s)?.files ?? {};
const shown = (s: MockSite) => Object.keys(filesNow(s)).filter((p) => manages(s) || !p.startsWith("_"));

/** The release that changed a file last. */
function lastChange(s: MockSite, path: string) {
  const sha = filesNow(s)[path]?.sha;
  const kept = [...s.releases].filter((r) => r.number <= s.environments[0]!.release).reverse();
  let at = 0;
  while (at + 1 < kept.length && !kept[at + 1]!.deleted && kept[at + 1]!.files[path]?.sha === sha) at++;
  return { release: kept[at], before: kept[at + 1]?.deleted !== undefined };
}

function row(s: MockSite, path: string): SiteFile {
  const f = filesNow(s)[path]!;
  const { release: r, before } = lastChange(s, path);
  return { path, name: path.split("/").pop()!, sha256: f.sha, content_type: f.type, size: f.size, changed_at: r?.at, changed_by: r?.by, changed_in: r?.number, before: before || undefined };
}

const byName = (a: string, b: string) => a.localeCompare(b, "en", { numeric: true });
const SORTS: Record<string, (a: SiteFile, b: SiteFile) => number> = { name: (a, b) => byName(a.name, b.name), size: (a, b) => a.size - b.size, kind: (a, b) => a.content_type.localeCompare(b.content_type) || byName(a.name, b.name), changed: (a, b) => (a.changed_at ?? "").localeCompare(b.changed_at ?? "") };

/** A style and a part of a page are used by all pages, a picture by the pages with its address in them. */
function usesOf(s: MockSite, path: string): FileUses {
  const files = filesNow(s);
  const pages = Object.keys(files).filter((p) => isPage(p) && !p.startsWith("_") && !p.startsWith(path.endsWith("/") ? path : "\0"));
  const inside = path.endsWith("/") ? Object.keys(files).filter((p) => p.startsWith(path)) : [path];
  const uses = (page: string) => page !== path && inside.some((p) => p.startsWith("_") || files[page]?.text?.includes(`/${p}`) || (isPage(p) && files[page]?.text?.includes(`"${addressOfPage(p)}"`)));
  const found = pages.filter(uses);
  return { pages: found.slice(0, 20).map((p) => ({ path: p, address: addressOfPage(p), title: titleOf(files[p]) })), total: found.length };
}

const LINES = 30;
function found(s: MockSite, q: string, offset: number): FoundFiles {
  const text = q.toLowerCase();
  const paths = shown(s).sort(byName);
  const names = paths.filter((p) => p.toLowerCase().includes(text));
  const lines = q.length < 2 ? [] : paths.flatMap((path) => (filesNow(s)[path]!.text ?? "").split("\n").flatMap((l, i) => (l.toLowerCase().includes(text) ? [{ path, line: i + 1, text: l.trim() }] : [])));
  return { release: s.environments[0]!.release, names: names.slice(0, 50).map((p) => row(s, p)), names_total: names.length, lines: lines.slice(offset, offset + LINES), lines_total: lines.length, skipped: 0, next: offset + LINES < lines.length ? offset + LINES : undefined };
}

/** The first line on which a value is opened and not closed. */
function broken(path: string, text: string): MakingFailure[] {
  const line = text.split("\n").findIndex((l) => /\{\{(?![^{]*\}\})/.test(l)) + 1;
  return line && /\.html$/.test(path) ? [{ file: path, line, message: "A “{{” has no “}}” after it." }] : [];
}

const saved = (s: MockSite, before: Files, after: Files, path: string): Omit<Saved, "release"> => {
  const pages = isPage(path) ? [path] : usesOf(s, path).pages.map((p) => p.path);
  const outputs = { added: after[path] && !before[path] ? pages : [], changed: before[path] && after[path] ? pages : [], removed: after[path] ? [] : pages };
  return { outputs, outputs_changed: pages.length };
};

/** Makes a release of changed files, unless somebody made one first. */
const change = (s: MockSite, base: number, files: Files, note: string) => changedSince(s, base) ?? publish(s, files, note);
const refused = (r: ReturnType<typeof change>): r is Exclude<ReturnType<typeof changedSince>, undefined> => r instanceof Response;

export const siteFileHandlers = [
  http.get(`${SITES_BASE}/:site/files/folder`, forSite("open", (s, request) => {
    const q = search(request);
    const path = q.get("path") ?? "";
    const inside = shown(s).filter((p) => p.startsWith(path)).map((p) => p.slice(path.length));
    const count = new Map<string, number>();
    inside.filter((p) => p.includes("/")).forEach((p) => count.set(p.split("/")[0]!, (count.get(p.split("/")[0]!) ?? 0) + 1));
    const sort = q.get("sort") ?? "name";
    const by = SORTS[sort.replace("-", "")]!;
    const words = (q.get("q") ?? "").toLowerCase();
    const items = inside.filter((p) => !p.includes("/") && p.toLowerCase().includes(words)).map((p) => row(s, path + p)).sort((a, b) => (sort.startsWith("-") ? by(b, a) : by(a, b)));
    const [page, per] = [Number(q.get("page") ?? 1), Number(q.get("per_page") ?? 50)];
    return HttpResponse.json({ environment: "dev", release: s.environments[0]!.release, path, can_change: manages(s), folders: [...count].map(([name, files]) => ({ name, path: `${path}${name}/`, files })).sort((a, b) => byName(a.name, b.name)), items: items.slice((page - 1) * per, page * per), total: items.length, all: items.length, filters: {}, page, per_page: per });
  })),
  http.get(`${SITES_BASE}/:site/files/search`, forSite("open", (s, request) => HttpResponse.json(found(s, (search(request).get("q") ?? "").trim(), Number(search(request).get("offset") ?? 0))))),
  http.get(`${SITES_BASE}/:site/files/uses`, forSite("open", (s, request) => HttpResponse.json(usesOf(s, search(request).get("path") ?? "")))),
  http.post(`${SITES_BASE}/:site/files/move`, forSite("manage", async (s, request) => {
    const b = (await request.json()) as { from: string; to: string; base: number; redirect: boolean; note: string };
    const files = filesNow(s);
    if (!files[b.from]) return problem(422, `There is no file “${b.from}” in dev.`);
    if (files[b.to]) return problem(422, `There is a file “${b.to}” already. Choose another name.`);
    const back = remember(s);
    const links = usesOf(s, b.from).pages;
    const [was, now] = isPage(b.from) ? [`"${addressOfPage(b.from)}"`, `"${addressOfPage(b.to)}"`] : [`/${b.from}`, `/${b.to}`];
    const { [b.from]: moved, ...rest } = files;
    const next: Files = { ...rest, [b.to]: moved!.text === undefined ? { ...moved!, type: typeOf(b.to) } : textFile(b.to, moved!.text) };
    links.forEach((p) => { next[p.path] = textFile(p.path, files[p.path]!.text!.split(was!).join(now)); });
    const redirects = b.redirect ? [{ from: addressOfPage(b.from), to: addressOfPage(b.to) }] : [];
    const made = change(s, b.base, redirects.length ? withRedirects(next, redirects) : next, b.note);
    return refused(made) ? made : HttpResponse.json({ release: made.number, files: 1, links: links.length, redirects, undo: mockUndo(back) });
  })),
  http.post(`${SITES_BASE}/:site/files/remove`, forSite("manage", async (s, request) => {
    const b = (await request.json()) as { path: string; base: number; note: string };
    const back = remember(s);
    const gone = Object.keys(filesNow(s)).filter((p) => (b.path.endsWith("/") ? p.startsWith(b.path) : p === b.path));
    if (!gone.length) return problem(422, `There is no file “${b.path}” in dev.`);
    const made = change(s, b.base, Object.fromEntries(Object.entries(filesNow(s)).filter(([p]) => !gone.includes(p))), b.note);
    return refused(made) ? made : HttpResponse.json({ release: made.number, files: gone.length, undo: mockUndo(back) });
  })),
  http.post(`${SITES_BASE}/:site/files/preview`, forSite("manage", async (s, request) => {
    const b = (await request.json()) as { path: string; content: string; page?: string };
    const failures = broken(b.path, b.content);
    if (failures.length) return HttpResponse.json({ failures } satisfies FilePreview);
    const own = isPage(b.path) && !b.path.startsWith("_");
    const page = own ? b.path : (b.page ?? usesOf(s, b.path).pages[0]?.path);
    if (!page) return HttpResponse.json({ failures: [] } satisfies FilePreview);
    const text = own ? b.content : (filesNow(s)[page]?.text ?? "");
    const css = b.path.endsWith(".css") ? b.content : (filesNow(s)["css/site.css"]?.text ?? "");
    return HttpResponse.json({ page: { path: page, address: addressOfPage(page), title: titleOf(filesNow(s)[page]) }, html: text.replace(/<link[^>]*>/, `<style>${css}</style>`), scripts: text.includes("<script"), failures: [] } satisfies FilePreview);
  })),
  http.post(`${SITES_BASE}/:site/files`, forSite("manage", async (s, request) => {
    const form = await request.formData();
    const folder = String(form.get("folder") ?? "");
    const files = form.getAll("files") as File[];
    const back = remember(s);
    const next = { ...filesNow(s) };
    for (const f of files) next[folder + f.name] = /^text|json|svg/.test(typeOf(f.name)) ? textFile(folder + f.name, await f.text()) : dataFile(folder + f.name, f.size, String(Date.now()));
    const made = change(s, Number(form.get("base")), next, String(form.get("note") || `Uploaded ${files.length} files`));
    return refused(made) ? made : HttpResponse.json({ release: { number: made.number }, undo: mockUndo(back) });
  })),
  http.get(`${SITES_BASE}/:site/file`, forSite("open", (s, request) => {
    const path = search(request).get("path") ?? "";
    const f = shown(s).includes(path) ? filesNow(s)[path] : undefined;
    if (!f) return problem(422, `There is no file “${path}” in dev.`);
    return HttpResponse.json({ environment: "dev", release: s.environments[0]!.release, path, content_type: f.type, body: f.text ?? "" });
  })),
  http.put(`${SITES_BASE}/:site/file`, forSite("manage", async (s, request) => {
    const b = (await request.json()) as { path: string; content: string; base: number; note?: string; dry_run?: boolean };
    const failures = broken(b.path, b.content);
    if (failures.length) return problem(422, `${failures[0]!.file}, line ${failures[0]!.line}: ${failures[0]!.message}`, { failures });
    const before = filesNow(s);
    const after = { ...before, [b.path]: textFile(b.path, b.content) };
    const effect = saved(s, before, after, b.path);
    if (b.dry_run) return changedSince(s, b.base) ?? HttpResponse.json(effect satisfies Saved);
    const made = change(s, b.base, after, b.note || `Changed ${b.path}`);
    return refused(made) ? made : HttpResponse.json({ ...effect, release: { number: made.number } } satisfies Saved);
  })),
];
