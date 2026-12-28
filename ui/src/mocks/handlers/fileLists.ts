import { http, HttpResponse } from "msw";

import type { FilePerson, FileRow } from "@/api/portal/hooks/resourceList";
import { holding } from "../data/attributeStore";
import { ago, assetProjects, ME } from "../data/assetStore";
import { addressOf, allFiles, COLLEAGUES, fileNamed, foldersOf, inLibrary, isShared, libraryOf, mockLibraries, openFiles, opened, OUTSIDERS, rowOfFile, scopeOf, shareRow, trashed, under } from "../data/fileStore";
import { isAdmin } from "../data/siteStore";
import { mockList, mockPlace, rowsAlone, type MockList } from "../serverList";
import { bulkAnswer, problem } from "./answers";
import { mockUndo } from "./shared";

// The files of every library, their folders and the people who have some
// (#3349 to #3352), and what is done with many files at once.

const AT = "/api/v1/portal/resources";
const MONTH = 30 * 86_400_000;

const by = <T,>(of: (row: T) => string | number) => (a: T, b: T) => {
  const [x, y] = [of(a), of(b)];
  return typeof x === "number" ? x - (y as number) : x.localeCompare(String(y));
};

const GROUPS: Record<string, string> = { pictures: "Images", documents: "Documents", tables: "Tables", media: "Video and audio", other: "Other" };

const files: MockList<FileRow> = {
  text: (r) => [r.name, r.filename, r.description, ...r.tags, r.path, r.found?.parts.map((p) => p.text).join("")],
  filters: {
    group: (r) => [r.group],
    kind: (r) => [r.kind],
    tag: (r) => r.tags,
    person: (r) => [r.uploader_email],
    project: (r) => {
      // A file of a project's own library is one of its files without a link.
      const ids = [...new Set([...r.projects.map((p) => p.id), ...(r.library.startsWith("project:") ? [r.library.slice(8)] : [])])];
      return ids.length ? ids.flatMap((id) => [id, `only:${id}`]) : ["none"];
    },
    may: (r) => [r.may_change ? "change" : "read"],
    shared_by: (r) => (r.shared ? [r.shared.by] : []),
    new: (r) => (r.new ? ["yes"] : []),
    unopened: (r) => (!r.last_read_at || Date.now() - Date.parse(r.last_read_at) > MONTH ? ["30d"] : []),
  },
  times: { changed: (r) => r.updated_at },
  sorts: { name: by((r) => r.name.toLowerCase()), changed: by((r) => r.updated_at), size: by((r) => r.size_bytes), person: by((r) => r.changed_by), shared: by((r) => r.shared?.at ?? "") },
  order: by((r) => r.name.toLowerCase()),
  labels: {
    group: (v) => GROUPS[v] ?? v,
    project: (v) => assetProjects.find((p) => p.id === v.replace("only:", ""))?.name ?? "No project",
    may: (v) => (v === "change" ? "Can edit" : "Can view"),
    unopened: () => "Not opened in the last 30 days",
  },
};

/** Words that stand in two of the files and not in their names. */
const INSIDE: Record<string, [string, string]> = {
  "First week.md": ["…people start with the till, then returns, then the opening of the store in the morning. Each step takes one day.", "opening"],
  "Notes from the site visit.md": ["…floor is even, and the front door sticks. Before the opening we need two more sockets behind the till, and a new lock.", "opening"],
};

function found(row: FileRow, q: string): FileRow {
  const [text, word] = INSIDE[row.name] ?? [];
  if (!text || !word || !q || !word.startsWith(q.toLowerCase())) return row;
  const [before = "", after = ""] = text.split(word);
  return { ...row, found: { parts: [{ text: before }, { text: word, match: true }, { text: after }] } };
}

function rowsFor(request: Request): FileRow[] {
  const asked = new URL(request.url).searchParams;
  const [library, path, q] = [asked.get("library") ?? "", asked.get("path") ?? "", asked.get("q")?.trim() ?? ""];
  const direct = asked.get("direct") === "true";
  const terms = asked.getAll("attr").map((t) => holding(t)).map((h) => new Set(typeof h === "string" ? [] : h.filter((x) => x.kind === "resource").map((x) => x.id)));
  const shares = library === "shared";
  return openFiles()
    .filter(inLibrary(library))
    .filter((r) => (direct ? r.path === path : under(r.path, path)) && terms.every((ids) => ids.has(r.id)))
    .map((r) => found(shares || libraryOf(r) === "" ? shareRow(r) : rowOfFile(r), q));
}

/** The order of what was shared, unless another is asked for. */
const listFor = (request: Request): MockList<FileRow> =>
  (new URL(request.url).searchParams.get("library") === "shared" ? { ...files, order: (a, b) => (b.shared?.at ?? "").localeCompare(a.shared?.at ?? "") } : files);

const HOUR = 3_600_000;

/** What one person put into one folder within an hour is one row. A file that is only shared does not tell its folder, and stays by itself. */
function byUpload(files: FileRow[], perPage: number) {
  const rows: FileRow[] = [];
  for (const f of files) {
    const into = rows.find((r) => r.library !== "shared" && r.library === f.library && r.path === f.path && r.changed_by === f.changed_by && Date.parse(r.updated_at) - Date.parse(f.updated_at) < HOUR);
    if (into) into.upload = { files: (into.upload?.files ?? 1) + 1 };
    else rows.push({ ...f });
  }
  return HttpResponse.json({ ...rowsAlone(rows, 1, perPage), removed_filters: [] });
}

async function answer(request: Request) {
  const url = new URL(request.url);
  const known = (v: string) => v === "none" || assetProjects.some((p) => p.id === v.replace("only:", ""));
  const asked = url.searchParams.getAll("f.project");
  const removed = asked.some((v) => !known(v)) ? ["project"] : [];
  if (removed.length) {
    url.searchParams.delete("f.project");
    asked.filter(known).forEach((v) => url.searchParams.append("f.project", v));
  }
  const perPage = url.searchParams.get("per_page") ?? "50";
  if (url.searchParams.get("group") === "uploads") {
    if (url.searchParams.get("sort") !== "-changed") return problem(400, "group=uploads needs sort=-changed");
    url.searchParams.set("per_page", "100000");
  }
  const library = url.searchParams.get("library") ?? "";
  if ((library === "colleagues" && !isAdmin()) || (/^(persona|project):/.test(library) && !mockLibraries().some((l) => l.library === library))) return problem(404, "this library is not there, or you cannot open it");
  const res = mockList(new Request(url), rowsFor(request), listFor(request), { removed_filters: removed });
  if (!res.ok) return res;
  const body = (await res.json()) as { items: FileRow[]; filters: Record<string, { value: string }[]> };
  if (url.searchParams.get("group") === "uploads") return byUpload(body.items, Number(perPage));
  if (!body.filters.project) return HttpResponse.json(body);
  body.filters.project = body.filters.project.filter((v) => !v.value.startsWith("only:") || asked.includes(v.value));
  return HttpResponse.json(body);
}

function folders(request: Request) {
  const asked = new URL(request.url).searchParams;
  const [library, path, q] = [asked.get("library") ?? "", asked.get("path") ?? "", (asked.get("q") ?? "").trim().toLowerCase()];
  const libraries = library && !["projects", "outside", "colleagues"].includes(library) ? [library] : [...new Set(openFiles().filter(inLibrary(library)).map(libraryOf))].filter(Boolean);
  const all = libraries.filter((l) => l !== "shared").flatMap(foldersOf);
  const here = all.find((f) => f.path === path);
  if (path && !here) return problem(404, "this folder is not there");
  const items = all.filter((f) => (q ? f.path !== path && under(f.path, path) && `${f.name} ${f.description}`.toLowerCase().includes(q) : f.path.startsWith(path ? `${path}/` : "") && !f.path.slice(path ? path.length + 1 : 0).includes("/")));
  return HttpResponse.json({ items: items.slice(0, 200), total: items.length, ...(path && { folder: here }) });
}

function peopleOf(of: string): FilePerson[] {
  const listed = of === "outside" ? OUTSIDERS : COLLEAGUES;
  return listed.map((p) => {
    const theirs = allFiles.filter((r) => r.scope_id === p.id && !trashed.has(r.id));
    const rows = theirs.map(rowOfFile);
    return {
      ...(!p.email && { id: p.id }), library: `user:${p.email || p.id}`, email: p.email, name: p.name, persona: p.persona, persona_name: p.persona_name, ...("responsible" in p && p.responsible ? { responsible: String(p.responsible) } : {}),
      files: theirs.length, size_bytes: theirs.reduce((n, r) => n + r.size_bytes, 0), newest_at: rows.length ? rows.reduce((at, r) => (r.updated_at > at ? r.updated_at : at), "") : null, new: rows.filter((r) => r.new).length, may_change: isAdmin(),
    };
  });
}

const people: MockList<FilePerson> = {
  text: (p) => [p.name, p.email, p.id, p.persona_name],
  filters: { persona: (p) => [p.persona ?? ""], new: (p) => (p.new ? ["yes"] : []) },
  sorts: { name: by((p) => p.name || p.library), files: by((p) => p.files), size: by((p) => p.size_bytes), newest: by((p) => p.newest_at ?? "") },
  order: (a, b) => (b.newest_at ?? "").localeCompare(a.newest_at ?? ""),
  labels: { persona: (v) => [...OUTSIDERS, ...COLLEAGUES].find((p) => p.persona === v)?.persona_name ?? v },
};

interface Bulk {
  action: "share" | "add_to_project" | "move" | "add_tags" | "remove_tags" | "trash";
  ids: string[];
  args: { library?: string; path?: string; tags?: string[]; project_ids?: string[] };
}

const NOT_YOURS = "Can view";

function doOne(id: string, { action, args }: Bulk): string | undefined {
  const r = fileNamed(id);
  if (!r) return "not found or no access";
  const row = rowOfFile(r);
  if (!(action.endsWith("tags") ? row.may_change : row.may_move) && action !== "add_to_project") return NOT_YOURS;
  if (action === "add_tags") r.tags = [...new Set([...r.tags, ...(args.tags ?? [])])];
  if (action === "remove_tags") r.tags = r.tags.filter((t) => !args.tags?.includes(t));
  if (action === "trash") trashed.add(id);
  if (action === "move") {
    const to = scopeOf(args.library ?? "mine");
    const uri = addressOf(to, args.path ?? "", r.filename);
    if (allFiles.some((x) => x !== r && !trashed.has(x.id) && x.uri === uri)) return `A file called ${r.filename} is already there`;
    Object.assign(r, to, { path: args.path ?? "", uri });
  }
  return undefined;
}

async function doBulk(sent: Bulk) {
  if (sent.ids.length === 0 || sent.ids.length > 500) return problem(400, "ids names from 1 to 500 files");
  const before = sent.ids.map(fileNamed).flatMap((r) => (r ? [{ r, was: { ...r } }] : []));
  const done = (await bulkAnswer({ action: sent.action, ids: sent.ids }, (id) => doOne(id, sent)).json()) as { applied: string[] };
  const undo = sent.action !== "trash" && done.applied.length ? { undo: mockUndo(() => before.forEach(({ r, was }) => Object.assign(r, was))) } : {};
  return HttpResponse.json({ ...done, ...undo });
}

function whoOpens(id: string) {
  const r = fileNamed(id);
  if (!r) return problem(404, "file not found");
  const row = rowOfFile(r);
  const others = isShared(r) ? [{ email: ME, why: ["Shared with them"] }] : [];
  return HttpResponse.json({
    total: 1 + others.length, counted: row.may_move, named: row.may_move, people: row.may_move ? [{ email: r.uploader_email, why: ["Uploaded it"], owner: true }, ...others] : [],
    personas: r.scope === "persona" ? [{ name: r.scope_id, people: 6 }] : [], everyone: r.scope === "global", link: false,
  });
}

/** What names a file. The opening hours are used by one of every kind. */
function usesOf(id: string) {
  const r = fileNamed(id);
  if (!r) return problem(404, "file not found");
  const many = /^(Opening hours|SQL Style)/.test(r.display_name);
  const data = many ? [
    { kind: "site", id: "site-stores", name: "Store handbook", href: "/portal/sites/site-stores" },
    { kind: "prompt", id: "p1", name: "Weekly summary", href: "/portal/prompts/p1" },
    { kind: "automation", id: "script-001", name: "Weekly report", href: "/portal/automations/script-001" },
    { kind: "asset", id: "ast-001", name: "Q4 Revenue Dashboard", href: "/portal/assets/ast-001" },
    { kind: "knowledge_page", id: "kp-001", name: "How sales are counted", href: "/portal/knowledge/pages/kp-001" },
  ] : [];
  return HttpResponse.json({ used_by: { data, total: data.length + (many ? 2 : 0), hidden: many ? 2 : 0 } });
}

export const fileListHandlers = [
  http.get(`${AT}/libraries`, () => HttpResponse.json({ items: mockLibraries() })),
  http.get(`${AT}/folders`, ({ request }) => folders(request)),
  http.get(`${AT}/list`, ({ request }) => answer(request)),
  http.get(`${AT}/people`, ({ request }) => {
    const of = new URL(request.url).searchParams.get("of") ?? "";
    if (of === "colleagues" && !isAdmin()) return problem(403, "this list is for administrators");
    return mockList(request, peopleOf(of), people);
  }),
  http.post(`${AT}/bulk`, async ({ request }) => doBulk((await request.json()) as Bulk)),
  http.get(`${AT}/:id/place`, ({ request, params }) => HttpResponse.json(mockPlace(request, rowsFor(request), listFor(request), String(params.id)))),
  http.get(`${AT}/:id/who-can-open`, ({ params }) => whoOpens(String(params.id))),
  http.get(`${AT}/:id/uses`, ({ params }) => usesOf(String(params.id))),
  http.post(`${AT}/:id/opened`, ({ params }) => {
    opened(String(params.id));
    return new HttpResponse(null, { status: 204 });
  }),
  http.get(`${AT}/:id/ended-share`, ({ params }) => (params.id === "ended" ? HttpResponse.json({ name: "Budget for the opening.xlsx", ended_by: "lisa.chang@example.com", ended_at: ago(MONTH / 10) }) : problem(404, "no share with you ended"))),
];
