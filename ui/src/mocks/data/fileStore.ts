import { MOCKUPS } from "../isMockups";
import type { Resource, ResourceVersion } from "@/api/resources/types";
import type { FileRow, FolderRow, LibraryRow } from "@/api/portal/hooks/resourceList";
import { ago, assetProjects, ME } from "./assetStore";
import { isAdmin } from "./siteStore";
import { mockResourceFolders, mockResources, mockResourceVersions } from "./resources";

// The files of the mock portal: the ones written by hand, and enough others to
// fill every library, a very large folder and the folders of many people.

const HOUR = 3_600_000;
const DAY = 24 * HOUR;

type Scope = Resource["scope"];
type Lib = { scope: Scope; scope_id?: string };

const MINE: Lib = { scope: "user", scope_id: ME };
const GLOBAL: Lib = { scope: "global", scope_id: "" };
const persona = (id: string): Lib => ({ scope: "persona", scope_id: id });
const project = (i: number): Lib => ({ scope: "project", scope_id: assetProjects[i]!.id });
const personOf = (id: string): Lib => ({ scope: "user", scope_id: id });

const TYPES: Record<string, string> = {
  pdf: "application/pdf", csv: "text/csv", md: "text/markdown", png: "image/png", svg: "image/svg+xml", html: "text/html", json: "application/json", txt: "text/plain", zip: "application/zip", mp4: "video/mp4",
  xlsx: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", docx: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", sql: "application/sql",
};

const LISA = "lisa.chang@example.com";
const MARCUS = "marcus.johnson@example.com";
const DAVID = "david.park@example.com";

type Made = [lib: Lib, path: string, name: string, description: string, tags: string[], hours: number, bytes: number, by: string];

const MADE: Made[] = [
  [MINE, "drafts", "Notes from the site visit.md", "", [], 48, 5_200, ME],
  [MINE, "drafts", "Letter to the landlord.docx", "First version, for Lisa to read.", ["lease"], 8, 41_000, ME],
  [MINE, "reports", "Returns, November.xlsx", "Returns for each store and reason.", ["returns", "weekly"], 50, 91_000, ME],
  [MINE, "reports", "Returns, October.xlsx", "", ["returns"], 34 * 24, 87_000, ME],
  [MINE, "reports", "Sales by store.csv", "One line for each store and day.", ["sales"], 11, 1_400_000, ME],
  ...Array.from({ length: 9 }, (_, i): Made => [MINE, "photos", `Front window ${i + 1}.png`, "", i % 2 ? ["windows"] : [], 140 + i, 2_100_000 + i * 90_000, ME]),
  [GLOBAL, "stores", "Opening hours of all stores.xlsx", "The hours that the website shows.", ["opening"], 47, 61_000, MARCUS],
  [GLOBAL, "stores/maps", "Store map.svg", "", [], 300, 38_000, MARCUS],
  [GLOBAL, "training", "First week.md", "What a new colleague does in the first week.", ["training"], 5 * 24, 6_100, MARCUS],
  [GLOBAL, "policies", "Returns without a receipt, with the exceptions for gift cards, opened packages and online orders that were paid in two parts.pdf", "What the stores do when somebody has no receipt.", ["returns", "policy"], 9 * 24, 240_000, LISA],
  [persona("analyst"), "how-to", "Reading the sales table.md", "", ["sales"], 15, 8_400, DAVID],
  [persona("analyst"), "how-to", "Store numbers.csv", "The number of each store, as the tills use it.", ["stores"], 90, 12_000, DAVID],
  [project(0), "opening", "Opening checklist.pdf", "Everything that is ready before the doors open.", ["opening"], 3, 240_000, LISA],
  [project(0), "contracts", "Lease.pdf", "Signed by both sides.", ["lease"], 6 * 24, 1_900_000, ME],
  [project(1), "", "Test results.csv", "", [], 30, 18_000, MARCUS],
  [project(2), "contracts", "Booking service, signed.pdf", "Signed by both sides.", ["contract"], 72, 410_000, ME],
  [project(2), "contracts/drafts", "Booking service, draft 2.docx", "", ["contract"], 200, 38_000, MARCUS],
  [project(2), "launch", "Launch checklist.xlsx", "Everything that is ready before the site opens.", ["launch"], 3, 61_000, LISA],
  [project(2), "launch", "Letter to customers.md", "", ["launch"], 26, 4_100, ME],
  ...Array.from({ length: 6 }, (_, i): Made => [project(2), "photos", `Session room ${i + 1}.png`, "", [], 25 + i, 1_800_000 + i * 70_000, MARCUS]),
];

const PICKED = ["invoices", "deliveries", "receipts", "schedules"];

/** A folder with more than one page of files. */
const MANY: Made[] = Array.from({ length: 330 }, (_, i): Made => {
  const month = String(1 + (i % 12)).padStart(2, "0");
  return [GLOBAL, "archive", `${PICKED[i % 4]!.replace(/^./, (c) => c.toUpperCase())} ${2024 + (i % 3)}-${month}, part ${i + 1}.${["pdf", "csv", "xlsx", "png"][i % 4]}`, "", i % 7 ? [] : ["archive"], 400 + i * 3, 20_000 + i * 3_100, [LISA, MARCUS, DAVID][i % 3]!];
});

/** What others shared: who, when, and what the reader may do with it. */
const SHARED: [Made, { by: string; hours: number; may: "read" | "change"; persona?: string; new?: boolean }][] = [
  [[personOf("lisa.chang"), "own", "Budget for the opening.xlsx", "The money for the first three months.", ["opening"], 20, 74_000, LISA], { by: LISA, hours: 10, may: "read", new: true }],
  [[personOf("marcus.johnson"), "texts", "Speech for the opening.docx", "", [], 26, 3_500_000, MARCUS], { by: MARCUS, hours: 22 * 24, may: "change" }],
  [[personOf("lisa.chang"), "plans", "Floor plan.pdf", "The second floor, with the new stairs.", ["plans"], 70, 5_100_000, LISA], { by: LISA, hours: 60, may: "read" }],
  [[personOf("david.park"), "tables", "Suppliers.csv", "", ["suppliers"], 200, 9_000, DAVID], { by: DAVID, hours: 150, may: "read", persona: "analyst", new: true }],
];

export const OUTSIDERS = [
  { id: "sub-dana", email: "dana.reyes@supplier.example.com", name: "Dana Reyes", persona: "supplier", persona_name: "Supplier", responsible: LISA, files: 9, fresh: 3 },
  { id: "sub-sam", email: "sam.ortiz@supplier.example.com", name: "Sam Ortiz", persona: "supplier", persona_name: "Supplier", responsible: LISA, files: 4, fresh: 0 },
  { id: "sub-kay", email: "kay.lindqvist@builder.example.com", name: "Kay Lindqvist", persona: "builder", persona_name: "Builder", responsible: MARCUS, files: 61, fresh: 1 },
  { id: "7c0a2f5e-9b1d-4d63-8a55-0f1e2d3c4b5a", email: "", name: "", persona: "supplier", persona_name: "Supplier", responsible: "", files: 2, fresh: 0 },
];

const FIRST = ["Amara", "Bruno", "Chloe", "Dario", "Edith", "Farid", "Greta", "Hugo", "Ines", "Jonas"];
const LAST = ["Abel", "Brandt", "Costa", "Dahl", "Evans", "Ferro"];
export const COLLEAGUES = [
  { id: LISA, email: LISA, name: "Lisa Chang", files: 7 },
  { id: MARCUS, email: MARCUS, name: "Marcus Johnson", files: 3 },
  ...Array.from({ length: 58 }, (_, i) => {
    const [first, last] = [FIRST[i % 10]!, LAST[Math.floor(i / 10)]!];
    return { id: `${first}.${last}@example.com`.toLowerCase(), email: `${first}.${last}@example.com`.toLowerCase(), name: `${first} ${last}`, files: 1 + (i % 5) };
  }),
].map((p, i) => ({ ...p, persona: ["analyst", "store-manager", "finance"][i % 3]!, persona_name: ["Analyst", "Store manager", "Finance"][i % 3]! }));

const slug = (name: string) => name.toLowerCase().replace(/[^a-z0-9.]+/g, "-");

export const addressOf = ({ scope, scope_id }: Lib, path: string, filename: string) => `mcp://${[scope, ...(scope === "global" ? [] : [scope_id]), ...(path ? [path] : []), filename].join("/")}`;

let made = 0;
export function makeFile([lib, path, name, description, tags, hours, bytes, by]: Made): Resource {
  const filename = slug(name);
  const ending = filename.slice(filename.lastIndexOf(".") + 1);
  const at = ago(hours * HOUR);
  return {
    id: `file-${++made}`, ...lib, path, filename, original_filename: name, display_name: name, description, mime_type: TYPES[ending] ?? "application/octet-stream", size_bytes: bytes,
    s3_key: `resources/${filename}`, uri: addressOf(lib, path, filename), tags, uploader_sub: by, uploader_email: by,
    created_at: new Date(Date.parse(at) - 20 * DAY).toISOString(), updated_at: at, index_policy: ending === "zip" ? "metadata" : "full", index_policy_explicit: false,
    ...(made % 4 && { last_read_at: ago((made % 70) * DAY) }),
  };
}

const filesOf = (people: { id: string; email: string; files: number }[]) => people.flatMap((p, i) => Array.from({ length: p.files }, (_, n): Made => {
  const kind = (i + n) % 4;
  return [personOf(p.id), n % 3 ? "" : PICKED[i % 4]!, `${["Offer", "Delivery note", "Photo of the damage", "Price list"][kind]} ${n + 1}.${["pdf", "pdf", "png", "xlsx"][kind]}`, "", [], 5 + i * 30 + n * 50, 80_000 + n * 7_000, p.email || p.id];
}));

const shares = new Map<string, NonNullable<FileRow["shared"]>>();
const fresh = new Set<string>();

const shared = SHARED.map(([file, s]) => {
  const r = makeFile(file);
  shares.set(r.id, { by: s.by, at: ago(s.hours * HOUR), may: s.may, ...(s.persona && { persona: s.persona }) });
  if (s.new) fresh.add(r.id);
  return r;
});

/** Every file: also those that the reader has no right to. */
export const allFiles: Resource[] = [...mockResources.resources, ...[...MADE, ...MANY].map(makeFile), ...shared, ...filesOf(OUTSIDERS).map(makeFile), ...filesOf(COLLEAGUES).map(makeFile)];

for (const p of OUTSIDERS) allFiles.filter((r) => r.scope_id === p.id).slice(0, p.fresh).forEach((r) => fresh.add(r.id));

mockResourceFolders.push(
  { scope: "user", scope_id: ME, path: "new-ideas", created_at: ago(DAY) },
  { scope: "persona", scope_id: "analyst", path: "examples", created_at: ago(3 * DAY) },
);

export const trashed = new Set<string>();
/** Folders of Global that the analyst may change. */
export const GRANTED = ["training"];
const DESCRIBED = new Map([[`user ${ME} reports`, "Monthly reports for the head office."], ["global  policies", "The rules of the company. Ask Lisa before you change one."]]);

export const purposeOf = ({ scope, scope_id }: Lib, path: string) => DESCRIBED.get(`${scope} ${scope_id} ${path}`) ?? "";
export const setPurpose = ({ scope, scope_id }: Lib, path: string, text: string) => void DESCRIBED.set(`${scope} ${scope_id} ${path}`, text);

export const fileNamed = (id: string) => allFiles.find((r) => r.id === id && !trashed.has(r.id));
export const opened = (id: string) => void fresh.delete(id);

const isOutside = (id?: string) => OUTSIDERS.some((p) => p.id === id);
/** The projects of somebody who is no administrator. In the second one they only read. */
const PROJECTS_OPEN = [assetProjects[0]!.id, assetProjects[2]!.id];
const READ_ONLY = `project:${assetProjects[2]!.id}`;
const PERSONAS = ["analyst", "store-manager", "inventory-analyst", "data-engineer"];

/** The library of a file as the server names it, or "" for one that is closed to the reader. */
export function libraryOf(r: Lib & { id?: string }): string {
  if (r.scope === "global") return "global";
  if (r.scope === "persona") return isAdmin() || r.scope_id === "analyst" ? `persona:${r.scope_id}` : "";
  if (r.scope === "project") return isAdmin() || PROJECTS_OPEN.includes(r.scope_id ?? "") ? `project:${r.scope_id}` : "";
  if (r.scope_id === ME) return "mine";
  if (r.id && shares.has(r.id) && !isAdmin()) return "shared";
  if (isOutside(r.scope_id) || isAdmin()) return `user:${r.scope_id}`;
  return "";
}

export const scopeOf = (library: string): Lib => {
  if (library === "mine") return MINE;
  if (library === "global") return GLOBAL;
  const [scope, ...id] = library.split(":");
  return { scope: scope as Scope, scope_id: id.join(":") };
};

const mayChange = (library: string, path: string, r?: Resource) => {
  if (library === "mine" || isAdmin()) return true;
  if (library === "global") return GRANTED.some((g) => path === g || path.startsWith(`${g}/`));
  return library === "persona:analyst" || (library.startsWith("project:") && library !== READ_ONLY) || (r !== undefined && shares.get(r.id)?.may === "change");
};

const KINDS: [RegExp, string, FileRow["group"]][] = [
  [/^text\/(csv|tab)/, "csv", "tables"], [/spreadsheetml|ms-excel/, "book", "tables"], [/pdf/, "pdf", "documents"], [/svg/, "svg", "pictures"], [/^image\//, "picture", "pictures"], [/^video\//, "video", "media"], [/^audio\//, "audio", "media"],
  [/wordprocessing|msword/, "word", "documents"], [/markdown/, "doc", "documents"], [/html/, "web", "documents"], [/json/, "json", "other"], [/sql|javascript|python/, "code", "other"], [/^text\//, "text", "documents"],
];
export const kindOfType = (type: string): [string, FileRow["group"]] => {
  const [, kind = "other", group = "other" as const] = KINDS.find(([is]) => is.test(type)) ?? [];
  return [kind, group];
};

const SITE_FOLDERS = ["stores", "brand"];
const NAMES: Record<string, string> = Object.fromEntries(assetProjects.map((p) => [`project:${p.id}`, p.name]));
const personNamed = (id: string) => [...OUTSIDERS, ...COLLEAGUES].find((p) => p.id === id || p.email === id);

export const libraryName = (library: string): string | undefined => {
  if (library.startsWith("user:")) return personNamed(library.slice(5))?.name || library.slice(5);
  return NAMES[library];
};

export function versionsOfFile(r: Resource): ResourceVersion[] {
  const kept = mockResourceVersions[r.id];
  if (kept?.length) return kept;
  const n = 1 + (Number(/\d+$/.exec(r.id)?.[0] ?? 0) % 4);
  const all = Array.from({ length: n }, (_, i): ResourceVersion => ({
    resource_id: r.id, version: n - i, mime_type: r.mime_type, size_bytes: Math.max(12, r.size_bytes - i * 40), s3_key: r.s3_key,
    uploader_sub: r.uploader_sub, uploader_email: i % 2 ? MARCUS : r.uploader_email, created_at: new Date(Date.parse(r.updated_at) - i * 6 * DAY).toISOString(),
    ...(i % 2 === 0 && n - i > 1 && { change_summary: "Uses the numbers of last week" }),
  }));
  mockResourceVersions[r.id] = all;
  return all;
}

/** One that a site shows from the day after tomorrow, and one whose export stopped at a limit. */
function setAside() {
  const [waits, cut] = ["res-004", "res-008"].map((id) => allFiles.find((r) => r.id === id));
  if (waits) Object.assign(waits, { visible_from: new Date(Date.now() + 2 * DAY).toISOString(), on_sites: { names: ["Store handbook"], others: false } });
  if (cut) versionsOfFile(cut)[0]!.metadata = { truncated: true, limit_applied: 100_000, limit_unit: "rows" };
}
setAside();

/** A file as the list answers with it. */
export function rowOfFile(r: Resource): FileRow {
  const library = libraryOf(r);
  const [kind, group] = kindOfType(r.mime_type);
  const [head] = versionsOfFile(r);
  const share = shares.get(r.id);
  const may = mayChange(library, r.path, r);
  const n = Number(/\d+$/.exec(r.id)?.[0] ?? 0);
  const linked = r.scope === "project" ? [{ id: r.scope_id ?? "", name: NAMES[`project:${r.scope_id}`]! }] : n % 5 === 3 ? [assetProjects[n % assetProjects.length]!] : [];
  return {
    id: r.id, name: r.display_name, filename: r.original_filename ?? r.filename, library, ...(library !== "shared" && { path: r.path }), ...(library.includes(":") && { library_name: libraryName(library) }),
    description: r.description, kind, group, content_type: r.mime_type, size_bytes: r.size_bytes, tags: r.tags, version: head!.version, created_at: r.created_at, updated_at: r.updated_at,
    uploader_email: r.uploader_email, changed_by: head!.uploader_email, last_read_at: r.last_read_at ?? null, visible_from: r.visible_from, visible_until: r.visible_until,
    on_site: r.scope === "global" && SITE_FOLDERS.some((f) => r.path === f || r.path.startsWith(`${f}/`)), has_thumbnail: Boolean(r.thumbnail_s3_key), has_dark_thumbnail: Boolean(r.thumbnail_dark_s3_key),
    new: fresh.has(r.id), may_change: may, may_move: may && library !== "shared", may_delete: may && library !== "shared", ...(share && !isAdmin() && { shared: share }), projects: linked, attributes: [],
  };
}

/** The files that the reader can open. An administrator sees what was shared with them too. */
export const openFiles = (): Resource[] => allFiles.filter((r) => !trashed.has(r.id) && (libraryOf(r) !== "" || shares.has(r.id)));

export const isShared = (r: Resource) => shares.has(r.id);
export const shareRow = (r: Resource): FileRow => {
  const { path: _path, library_name: _name, ...row } = rowOfFile(r);
  const shared = shares.get(r.id)!;
  return { ...row, library: "shared", shared, may_change: shared.may === "change", may_move: false, may_delete: false };
};

/** A person's files are kept by their id, and asked for by their address too. */
const named = (library: string) => {
  const person = library.startsWith("user:") ? personNamed(library.slice(5)) : undefined;
  return person ? `user:${person.id}` : library;
};

export const inLibrary = (asked: string) => (r: Resource): boolean => {
  const own = libraryOf(r);
  const library = named(asked);
  switch (library) {
    case "": return true;
    case "shared": return isShared(r);
    case "projects": return own.startsWith("project:");
    case "outside": return r.scope === "user" && isOutside(r.scope_id);
    case "colleagues": return own.startsWith("user:") && !isOutside(r.scope_id);
    default: return own === library;
  }
};

const holds = (files: Resource[]) => ({
  files: files.length, size_bytes: files.reduce((n, r) => n + r.size_bytes, 0), new: files.filter((r) => fresh.has(r.id)).length,
  newest_at: files.length ? files.reduce((at, r) => (r.updated_at > at ? r.updated_at : at), "") : null,
});

export function mockLibraries(): LibraryRow[] {
  const files = openFiles();
  const of = (library: string, may_add: boolean, more: Partial<LibraryRow> = {}): LibraryRow => ({ library, name: libraryName(library) ?? "", ...holds(files.filter(inLibrary(library))), may_add, ...more });
  const admin = isAdmin();
  return [
    of("mine", true), of("shared", false), of("global", admin, admin ? {} : { may_add_folders: GRANTED }),
    ...(admin ? PERSONAS : PERSONAS.slice(0, 1)).map((p) => of(`persona:${p}`, true)),
    ...assetProjects.slice(0, 3).filter((p) => admin || PROJECTS_OPEN.includes(p.id)).map((p) => of(`project:${p.id}`, admin || `project:${p.id}` !== READ_ONLY)),
    of("outside", false, { people: OUTSIDERS.length }),
    ...(admin ? [of("colleagues", false, { people: COLLEAGUES.length })] : []),
  ];
}

const under = (path: string, folder: string) => folder === "" || path === folder || path.startsWith(`${folder}/`);

/** Every folder of a library, those without files too. */
/** Folders that are too large to move at once (#3730), as the list counts them. */
const HUGE: Record<string, { files: number }> = MOCKUPS ? { documentation: { files: 61_340 }, runbooks: { files: 24_918 } } : {};

export function foldersOf(asked: string): FolderRow[] {
  const library = named(asked);
  const at = scopeOf(library);
  const files = openFiles().filter((r) => inLibrary(library)(r) && libraryOf(r) === library);
  const stored = mockResourceFolders.filter((f) => f.scope === at.scope && f.scope_id === at.scope_id).map((f) => f.path);
  const paths = new Set([...files.map((r) => r.path), ...stored].flatMap((p) => p.split("/").filter(Boolean).map((_, i, all) => all.slice(0, i + 1).join("/"))));
  return [...paths].sort().map((path) => ({
    library, library_name: libraryName(library) ?? "", path, name: path.slice(path.lastIndexOf("/") + 1), description: purposeOf(at, path),
    ...holds(files.filter((r) => under(r.path, path))), ...(at.scope === "global" ? HUGE[path] : undefined), may_change: mayChange(library, path),
  }));
}

export { under };
