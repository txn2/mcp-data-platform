import { http, HttpResponse } from "msw";

import type { FolderMoveRequest, Resource, ResourceVersion } from "@/api/resources/types";
import { ME } from "../data/assetStore";
import { addressOf, allFiles, COLLEAGUES, fileNamed, libraryOf, OUTSIDERS, purposeOf, setPurpose, trashed, under, versionsOfFile } from "../data/fileStore";
import { pdfFixtureBytes } from "../data/pdfFixture";
import { resourceImageBytes } from "../data/resourceImages";
import { mockResourceFolders, mockResources, mockResourceUsage, mockResourceVersions } from "../data/resources";
import { fixtureTile, resourceTileSVG } from "../data/resourceTile";
import { isAdmin } from "../data/siteStore";
import { stale } from "./answers";
import { moveMockFolder } from "./folderMoves";
import { placeOfPage } from "../data/discussions";

// One file of Resources: its content, versions and picture, and the folders
// that files are kept in.

const AT = "/api/v1/resources";
const RENDER_MS = 1_500;
const KEPT = 10;

const refused = (status: number, error: string) => HttpResponse.json({ error }, { status });
const gone = () => refused(404, "not found");
const now = () => new Date().toISOString();

const TEXTS = new Map<string, string>();
const TABLE = ["store,region,week,sales,returns", "Harbor Street,North,48,48200.50,312.00", "Old Mill,South,48,39950.00,0.00", "Lake View,North,48,51000.00,1240.75", ""].join("\n");

/** What a file holds, so that its viewer has something of its kind to show. */
function textOf(r: Resource): string {
  const own = mockResources.content[r.id];
  if (own !== undefined) return own;
  const type = r.mime_type;
  if (type === "text/csv") return TABLE;
  if (type === "text/tab-separated-values") return TABLE.replace(/,/g, "\t");
  if (/sql/.test(type)) return `-- ${r.display_name}\n-- ${r.description}\n\nSELECT 1;\n`;
  if (type === "application/json") return `${JSON.stringify({ name: r.display_name, description: r.description }, null, 2)}\n`;
  if (type === "image/svg+xml") return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 320 180"><rect width="320" height="180" fill="#f4f6f8"/><path d="M20 150 L120 60 L200 110 L300 30" fill="none" stroke="#0b7285" stroke-width="8"/></svg>`;
  if (type.startsWith("text/")) return `# ${r.display_name.replace(/\.\w+$/, "")}\n\n${r.description || "48 stores reported, 2 did not."}\n\n- Harbor Street: 48,200\n- Old Mill: 39,950\n`;
  return `binary contents of ${r.filename}`;
}

/** A text as it may have been before: another number, or one line less. */
const olderText = (text: string) => {
  const other = text.replace(/\b(\d{2,})\b/, (n) => String(Number(n) - 1));
  return other === text ? text.trimEnd().split("\n").slice(0, -1).join("\n") : other;
};

/** Whoever has a file only by a share is not told where it is kept. */
const told = (r: Resource): Resource => (libraryOf(r) === "shared" ? { ...r, scope: "" as Resource["scope"], scope_id: "", path: "", uri: "" } : r);

const textAt = (r: Resource, version: number) => (version === versionsOfFile(r)[0]!.version ? textOf(r) : (TEXTS.get(`${r.id} ${version}`) ?? olderText(textOf(r))));

function bytes(r: Resource, text: string) {
  const image = resourceImageBytes(r.id) ?? (r.mime_type === "image/png" ? resourceImageBytes("res-029") : undefined);
  const body = image ?? (r.mime_type === "application/pdf" ? pdfFixtureBytes() : text);
  return new HttpResponse(body as BodyInit, { headers: { "Content-Type": r.mime_type } });
}

function addVersion(r: Resource, text: string, size: number, more: Partial<ResourceVersion>) {
  const all = versionsOfFile(r);
  const [head] = all;
  TEXTS.set(`${r.id} ${head!.version}`, textOf(r));
  mockResources.content[r.id] = text;
  Object.assign(r, { size_bytes: size, updated_at: now() });
  mockResourceVersions[r.id] = [{ ...head!, version: head!.version + 1, size_bytes: size, uploader_email: ME, created_at: r.updated_at, change_summary: undefined, restored_from: undefined, ...more }, ...all].slice(0, KEPT);
}

function picture(r: Resource, dark: boolean) {
  const text = textOf(r);
  const tile = fixtureTile(r.id, r.mime_type, text);
  if (tile?.kind === "image") return new HttpResponse(tile.bytes.slice().buffer as ArrayBuffer, { headers: { "Content-Type": tile.contentType } });
  const svg = tile?.kind === "svg" ? tile.svg : tile && resourceTileSVG(r.mime_type, text, dark);
  return svg ? new HttpResponse(svg, { headers: { "Content-Type": "image/svg+xml" } }) : refused(404, "no thumbnail");
}

const NOT_TAKEN = [".exe", ".sh", ".bat", ".cmd", ".ps1", ".msi", ".com", ".scr"];

/** localStorage["mock-upload"] = "never" keeps a file on its way. */
const onItsWay = () => globalThis.localStorage?.getItem("mock-upload") === "never";

async function upload(form: FormData) {
  if (onItsWay()) await new Promise(() => undefined);
  const file = form.get("file");
  if (!(file instanceof File)) return refused(400, "file is required");
  const filename = file.name.toLowerCase().split(" ").join("-");
  const ending = /\.[^.]+$/.exec(filename)?.[0] ?? "";
  if (NOT_TAKEN.includes(ending)) return refused(400, `invalid filename: file extension "${ending}" is not allowed`);
  const field = (name: string, or = "") => String(form.get(name) ?? or);
  const talk = form.has("discussion") ? placeOfPage(field("discussion")) : undefined;
  if (form.has("discussion") && !talk) return refused(404, "knowledge page not found");
  if (filename.includes("infected")) return refused(422, "The file scanner found something in this file.");
  const lib = talk ? { scope: "project" as const, scope_id: talk.project } : { scope: field("scope", "user") as Resource["scope"], scope_id: field("scope_id") };
  const path = talk ? talk.folder : field("path");
  const text = await file.text();
  const there = allFiles.find((r) => !trashed.has(r.id) && r.scope === lib.scope && r.scope_id === lib.scope_id && r.path === path && r.filename === filename);
  if (there) {
    if (form.get("if_exists") !== "skip_unchanged") return refused(409, "a resource with this library, folder, and filename already exists");
    if (mockResources.content[there.id] === text) return HttpResponse.json({ ...there, outcome: "unchanged" });
    addVersion(there, text, file.size, {});
    return HttpResponse.json({ ...there, outcome: "revised" });
  }
  const made: Resource = {
    id: `file-new-${allFiles.length + 1}`, ...lib, path, filename, original_filename: file.name, display_name: field("display_name", filename), description: field("description"),
    mime_type: file.type || "application/octet-stream", size_bytes: file.size, s3_key: `resources/${filename}`, uri: addressOf(lib, path, filename), tags: form.getAll("tags").map(String),
    uploader_sub: ME, uploader_email: ME, created_at: now(), updated_at: now(), index_policy: (form.get("index") as Resource["index_policy"]) ?? "full", index_policy_explicit: form.has("index"),
  };
  allFiles.push(made);
  mockResources.content[made.id] = text;
  mockResourceVersions[made.id] = [{ resource_id: made.id, version: 1, mime_type: made.mime_type, size_bytes: made.size_bytes, s3_key: made.s3_key, uploader_sub: ME, uploader_email: ME, created_at: made.created_at }];
  return HttpResponse.json({ ...made, outcome: "created" }, { status: 201 });
}

const TEXT_FIELDS = ["display_name", "description", "visible_from", "visible_until"] as const;

async function change(r: Resource, request: Request) {
  const late = stale(request, r.updated_at, "lisa.chang@example.com");
  if (late) return late;
  const body = (await request.json()) as Partial<Resource> & { content_type?: string; index?: Resource["index_policy"] };
  if (body.content_type === "image/svg+xml" && r.mime_type.startsWith("image/") && !r.filename.endsWith(".svg")) return refused(400, `${r.filename} is not an SVG image, so it can't be filed as image/svg+xml.`);
  const to = body.scope ? { scope: body.scope, scope_id: body.scope_id ?? "" } : { scope: r.scope, scope_id: r.scope_id };
  const uri = addressOf(to, body.path ?? r.path, r.filename);
  if (allFiles.some((x) => x !== r && !trashed.has(x.id) && x.uri === uri)) return refused(409, "a file with this name is already in that folder");
  for (const f of TEXT_FIELDS) if (typeof body[f] === "string") r[f] = body[f] || (f.startsWith("visible") ? undefined : "")!;
  Object.assign(r, to, { path: body.path ?? r.path, uri, updated_at: now() }, body.tags && { tags: body.tags }, body.content_type && { mime_type: body.content_type }, body.index && { index_policy: body.index, index_policy_explicit: true });
  return HttpResponse.json(told(r));
}

/** The older list, which pickers of other pages still read. */
function list(request: Request) {
  const asked = new URL(request.url).searchParams;
  const [scope, id, path, tag, q] = ["scope", "scope_id", "path", "tag", "q"].map((k) => asked.get(k)?.toLowerCase() ?? "");
  const found = mockResources.resources.filter((r) => (!scope || r.scope === scope) && (!id || r.scope_id === id) && under(r.path, path!) && (!tag || r.tags.some((t) => t.toLowerCase().includes(tag)))
    && [r.display_name, r.description, r.path, r.filename, r.tags.join(" ")].some((f) => f.toLowerCase().includes(q!)));
  found.sort((a, b) => b.updated_at.localeCompare(a.updated_at));
  const [offset, limit] = [Number(asked.get("offset") ?? 0), Number(asked.get("limit") ?? 100)];
  return HttpResponse.json({ resources: found.slice(offset, offset + limit), total: found.length });
}

interface Named { scope: Resource["scope"]; scope_id?: string; path: string; description?: string }
const libOf = ({ scope, scope_id = "" }: Named) => ({ scope, scope_id });
const holds = (lib: { scope: string; scope_id: string }, path: string) => allFiles.some((r) => !trashed.has(r.id) && r.scope === lib.scope && r.scope_id === lib.scope_id && under(r.path, path));

function makeFolder(body: Named) {
  const lib = libOf(body);
  if (holds(lib, body.path) || mockResourceFolders.some((f) => f.scope === lib.scope && f.scope_id === lib.scope_id && f.path === body.path)) return refused(409, "a folder already exists at that path");
  mockResourceFolders.push({ ...lib, path: body.path, created_at: now() });
  return HttpResponse.json(body, { status: 201 });
}

function dropFolder(body: Named) {
  const lib = libOf(body);
  if (holds(lib, body.path)) return refused(409, "the folder is not empty; delete or move its files first");
  const keep = mockResourceFolders.filter((f) => !(f.scope === lib.scope && f.scope_id === lib.scope_id && under(f.path, body.path)));
  const none = keep.length === mockResourceFolders.length;
  mockResourceFolders.splice(0, mockResourceFolders.length, ...keep);
  return none ? refused(404, "no folder at that path") : new HttpResponse(null, { status: 204 });
}

const one = (does: (r: Resource, request: Request, params: Record<string, unknown>) => Response | Promise<Response>) =>
  ({ params, request }: { params: Record<string, unknown>; request: Request }) => {
    const r = fileNamed(String(params["id"]));
    return r ? does(r, request, params) : gone();
  };

const SERVED = "stores";

export const fileHandlers = [
  http.post(`${AT}/folders/move`, async ({ request }) => {
    const { status, answer } = moveMockFolder((await request.json()) as FolderMoveRequest, allFiles, mockResourceFolders);
    return HttpResponse.json(answer, { status });
  }),
  http.get(`${AT}/folders/description`, ({ request }) => {
    const asked = new URL(request.url).searchParams;
    const named = { scope: asked.get("scope") as Resource["scope"], scope_id: asked.get("scope_id") ?? "" };
    return HttpResponse.json({ ...named, path: asked.get("path"), description: purposeOf(named, asked.get("path") ?? "") });
  }),
  http.put(`${AT}/folders/description`, async ({ request }) => {
    const body = (await request.json()) as Named;
    setPurpose(libOf(body), body.path, body.description ?? "");
    return HttpResponse.json(body);
  }),
  http.post(`${AT}/folders`, async ({ request }) => makeFolder((await request.json()) as Named)),
  http.delete(`${AT}/folders`, async ({ request }) => dropFolder((await request.json()) as Named)),
  http.get(`${AT}/people`, () => HttpResponse.json({ people: COLLEAGUES.map((p) => ({ scope_id: p.id, email: p.email, count: p.files })) })),
  http.get(`${AT}/external-folders`, () => HttpResponse.json({ folders: OUTSIDERS.map((p) => ({ scope_id: p.id, email: p.email, name: p.name, persona: p.persona, persona_display_name: p.persona_name })), manage: isAdmin() })),
  http.get(AT, ({ request }) => list(request)),
  http.post(AT, async ({ request }) => upload(await request.formData())),
  http.get(`${AT}/:id`, one((r) => HttpResponse.json({ ...told(r), ...(mockResourceUsage[r.id] ? { usage: mockResourceUsage[r.id] } : { usage: { reads_30d: 0, reads_90d: 0, last_read_at: r.last_read_at } }), ...(r.scope === "global" && under(r.path, SERVED) && { on_sites: { names: ["Store handbook"], others: false } }) }))),
  http.patch(`${AT}/:id`, one(change)),
  http.delete(`${AT}/:id`, one((r, request) => {
    if (r.scope === "global" && under(r.path, SERVED) && new URL(request.url).searchParams.get("force") !== "true") return HttpResponse.json({ detail: "the site Store handbook shows this file" }, { status: 409 });
    trashed.add(r.id);
    return new HttpResponse(null, { status: 204 });
  })),
  http.get(`${AT}/:id/thumbnail`, one((r, request) => picture(r, new URL(request.url).searchParams.get("variant") === "dark"))),
  http.delete(`${AT}/:id/thumbnail`, one((r) => {
    const drawn = { thumbnail_s3_key: r.thumbnail_s3_key ?? `thumbnails/${r.id}.png`, thumbnail_dark_s3_key: r.thumbnail_dark_s3_key };
    Object.assign(r, { thumbnail_s3_key: undefined, thumbnail_dark_s3_key: undefined, thumbnail_captured_at: undefined, thumbnail_dark_captured_at: undefined, thumbnail_failure: undefined, thumbnail_failed_at: undefined });
    // The platform draws it again a moment later.
    setTimeout(() => Object.assign(r, drawn, { thumbnail_captured_at: r.updated_at, thumbnail_dark_captured_at: drawn.thumbnail_dark_s3_key && r.updated_at }), RENDER_MS);
    return new HttpResponse(null, { status: 204 });
  })),
  http.get(`${AT}/:id/content`, one((r) => bytes(r, textOf(r)))),
  http.post(`${AT}/:id/content`, one(async (r, request) => {
    const form = await request.formData();
    const file = form.get("file");
    if (!(file instanceof File)) return refused(400, "file is required");
    addVersion(r, await file.text(), file.size, { change_summary: String(form.get("change_summary") ?? "") || undefined, mime_type: file.type || r.mime_type });
    return HttpResponse.json(told(r));
  })),
  http.get(`${AT}/:id/versions`, one((r) => HttpResponse.json({ versions: versionsOfFile(r), current: versionsOfFile(r)[0]!.version, max_versions: KEPT }))),
  http.get(`${AT}/:id/versions/:version/content`, one((r, _, { version }) => (versionsOfFile(r).some((v) => v.version === Number(version)) ? bytes(r, textAt(r, Number(version))) : gone()))),
  http.post(`${AT}/:id/versions/:version/restore`, one((r, _, { version }) => {
    const from = versionsOfFile(r).find((v) => v.version === Number(version));
    if (!from) return gone();
    addVersion(r, textAt(r, from.version), from.size_bytes, { restored_from: from.version });
    return HttpResponse.json(told(r));
  })),
];
