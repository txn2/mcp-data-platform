import { apiFetch } from "@/api/portal/client";
import { plural } from "@/lib/values";
import type { PickItem } from "@/lib/picker";
import { query } from "./base";
import type { FolderPlace } from "./site";

// Choosing a folder of Resources for a site (#3382, #3390, #3383). The server
// finds folders at any depth; before anything is typed, those at the top of
// each library are offered.

interface Folder {
  library: string;
  library_name?: string;
  path: string;
  files: number;
}
interface Library {
  library: string;
  name?: string;
}

const OWN = "mine";
const FIXED: Record<string, string> = { mine: "My files", global: "Global" };
/** Libraries of files that were shared belong to somebody else, so a site cannot show their folders. */
const NOT_OFFERED = ["shared", "outside", "colleagues"];
const MOST_LIBRARIES = 10;
const LISTED = 30;

export const libraryName = (library: string, name?: string) => FIXED[library] ?? (name || library.replace(/^persona:/, ""));

/** The library of a folder, as a site keeps it. */
export function placeOf(id: string, userID: string): Omit<FolderPlace, "content"> {
  const [library, ...path] = id.split("|");
  const folder = path.join("|");
  if (library === OWN) return { scope: "user", scope_id: userID, folder };
  const at = library!.indexOf(":");
  return at < 0 ? { scope: library!, scope_id: "", folder } : { scope: library!.slice(0, at), scope_id: library!.slice(at + 1), folder };
}

const idOf = (library: string, path: string) => `${library}|${path}`;
export const pickedId = (f: Pick<FolderPlace, "scope" | "scope_id" | "folder">, userID: string) =>
  idOf(f.scope === "global" ? "global" : f.scope === "user" && f.scope_id === userID ? OWN : `${f.scope}:${f.scope_id}`, f.folder);

const itemOf = (f: Folder): PickItem => ({ id: idOf(f.library, f.path), name: f.path, detail: plural(f.files, "file"), group: libraryName(f.library, f.library_name) });

export async function searchFolders(text: string): Promise<{ items: PickItem[]; total?: number }> {
  if (text.trim()) {
    const found = await apiFetch<{ items: Folder[]; total: number }>(`/resources/folders${query({ q: text.trim() })}`);
    return { items: found.items.slice(0, LISTED).map(itemOf), total: found.total };
  }
  const { items } = await apiFetch<{ items: Library[] }>("/resources/libraries");
  const libraries = items.filter((l) => !NOT_OFFERED.includes(l.library)).slice(0, MOST_LIBRARIES);
  const tops = await Promise.all(libraries.map((l) => apiFetch<{ items: Folder[] }>(`/resources/folders${query({ library: l.library })}`).then((r) => r.items.map((f) => ({ ...f, library_name: f.library_name ?? l.name })))));
  return { items: tops.flat().map(itemOf) };
}

/** The folders of the reader's own files, by their path. */
export async function searchOwnFolders(text: string): Promise<{ items: PickItem[]; total?: number }> {
  const { items, total } = await apiFetch<{ items: Folder[]; total?: number }>(`/resources/folders${query({ library: OWN, q: text.trim() })}`);
  return { items: items.slice(0, LISTED).map((f) => ({ id: f.path, name: f.path, detail: plural(f.files, "file") })), total };
}
