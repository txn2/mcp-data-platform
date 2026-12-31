import type { FolderMovePlan, FolderMoveRequest, FolderTooLarge, Resource } from "@/api/resources/types";
import { MOCKUPS } from "../isMockups";

/** A folder stored with or without files in it. */
interface StoredFolder {
  scope: string;
  scope_id: string;
  path: string;
}

/** The folder a mock site serves, which a move asks about first (#3570). */
export const SERVED_FOLDER = { scope: "global", path: "brand", site: "handbook" };

/** Folders with more files than one move carries, for the approved mockups (#3730). */
const LIMITS = { limit: 20_000, at_once: 500 };
const TOO_LARGE: Record<string, FolderTooLarge> = {
  documentation: { ...LIMITS, files: 61_340, direct: 1_204, folders: [{ path: "documentation/architecture", files: 18_420 }, { path: "documentation/drawings", files: 31_016 }, { path: "documentation/photos", files: 10_700 }] },
  runbooks: { ...LIMITS, files: 24_918, direct: 24_918, folders: [] },
};

const READERS: Record<string, (id: string) => string> = {
  global: () => "everyone signed in, except people of an external persona",
  persona: (id) => `everyone in the ${id} persona, and administrators`,
  project: () => "everyone on the project's team, and administrators",
  user: () => "only you, and administrators",
};

function under(path: string, folder: string): boolean {
  return path === folder || path.startsWith(folder + "/");
}

/**
 * moveMockFolder moves a folder of the fixtures as the server does (#3570):
 * the plan for a dry run, a refusal for a name taken or a site that serves the
 * folder, and otherwise every file and stored folder moved together.
 */
export function moveMockFolder(
  body: FolderMoveRequest,
  resources: Resource[],
  folders: StoredFolder[],
): { status: number; answer: FolderMovePlan | { error: string; plan?: FolderMovePlan; too_large?: FolderTooLarge } } {
  const large = MOCKUPS && body.scope === "global" ? TOO_LARGE[body.from] : undefined;
  if (large) return { status: 409, answer: { error: `"${body.from}" holds ${large.files} files, and one move carries ${large.limit}`, too_large: large } };
  const from = { scope: body.scope, id: body.scope_id ?? "" };
  const to = body.to_scope ? { scope: body.to_scope, id: body.to_scope_id ?? "" } : from;
  const carried = resources.filter((r) => r.scope === from.scope && (r.scope_id ?? "") === from.id && under(r.path, body.from));
  const stored = folders.filter((f) => f.scope === from.scope && f.scope_id === from.id && under(f.path, body.from));
  if (carried.length === 0 && stored.length === 0) {
    return { status: 404, answer: { error: "no resources are filed under that folder" } };
  }
  const next = (path: string) => body.to + path.slice(body.from.length);
  const address = (r: Resource) => `mcp://${[to.scope, ...(to.scope === "global" ? [] : [to.id]), next(r.path), r.filename].join("/")}`;
  const conflicts = carried.flatMap((r) => {
    const there = resources.find((x) => x.uri === address(r) && !carried.includes(x));
    return there ? [{ uri: there.uri, name: there.display_name }] : [];
  });
  const served = from.scope === SERVED_FOLDER.scope && (under(SERVED_FOLDER.path, body.from) || under(body.from, SERVED_FOLDER.path));
  const site = `and everyone who can open the site ${SERVED_FOLDER.site}`;
  const plan: FolderMovePlan = {
    from: body.from,
    to: body.to,
    files: carried.length,
    size_bytes: carried.reduce((n, r) => n + r.size_bytes, 0),
    folders: new Set([body.from, ...carried.map((r) => r.path), ...stored.map((f) => f.path)]).size,
    conflicts,
    conflict_count: conflicts.length,
    sites: { names: served ? [SERVED_FOLDER.site] : [], others: 0 },
    ...(served ? { confirm: "mock-confirm" } : {}),
    readers_now: READERS[from.scope]!(from.id) + (served ? `, ${site}` : ""),
    readers_after: READERS[to.scope]!(to.id),
    moved: [],
  };
  if (body.dry_run) return { status: 200, answer: plan };
  if (conflicts.length > 0) return { status: 409, answer: { error: `"${conflicts[0]!.name}" already answers there; nothing was moved`, plan } };
  if (served && body.confirm !== plan.confirm) {
    return { status: 409, answer: { error: `files of this folder are served by the site ${SERVED_FOLDER.site}`, plan } };
  }
  for (const f of stored) Object.assign(f, { scope: to.scope, scope_id: to.id, path: next(f.path) });
  plan.moved = carried.map((r) => {
    const from_uri = r.uri;
    Object.assign(r, { uri: address(r), path: next(r.path), scope: to.scope, scope_id: to.id });
    return { id: r.id, path: r.path, uri: r.uri, from_uri };
  });
  return { status: 200, answer: plan };
}
