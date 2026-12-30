import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { undoChange, type BulkResult, type UndoTicket } from "@/api/changes";
import { listQuery, useServerList, type ListPlace } from "@/api/list";
import { askTerms, type RowAttribute } from "@/components/attributes/termList";
import type { ListState } from "@/lib/list";
import { apiFetch } from "../client";
import type { NamedRef } from "./assetList";

// Files in their libraries and folders (#3349 to #3352).

/** Words of a file around what was looked for. */
export interface FoundPart {
  text: string;
  match?: boolean;
}

export interface FileRow {
  id: string;
  name: string;
  filename: string;
  /** "mine", "shared", "global", "persona:analyst", "project:p1", "user:ann@example.com" */
  library: string;
  library_name?: string;
  /** Left out for a file somebody shared: its folder is not told. */
  path?: string;
  description?: string;
  kind: string;
  group: "pictures" | "documents" | "tables" | "media" | "other";
  content_type: string;
  size_bytes: number;
  tags: string[];
  version: number;
  created_at: string;
  updated_at: string;
  uploader_email: string;
  changed_by: string;
  last_read_at?: string | null;
  /** When sites show it, where that is not always. */
  visible_from?: string | null;
  visible_until?: string | null;
  /** A site shows the folder it is in. */
  on_site: boolean;
  has_thumbnail: boolean;
  has_dark_thumbnail: boolean;
  new: boolean;
  may_change: boolean;
  may_move: boolean;
  /** Deleting it alone: what a person attached to a discussion is theirs to delete, and not to move. */
  may_delete: boolean;
  shared?: { by: string; at: string; may: "read" | "change"; persona?: string };
  projects: NamedRef[];
  attributes: RowAttribute[];
  found?: { parts: FoundPart[] };
  /** In the list by upload: the row stands for so many files, and this is the newest. */
  upload?: { files: number };
}

export interface LibraryRow {
  library: string;
  name?: string;
  files: number;
  size_bytes: number;
  newest_at?: string | null;
  new: number;
  may_add: boolean;
  /** Where the reader may add, when not everywhere. */
  may_add_folders?: string[];
  /** Outside and colleagues: how many people have files. */
  people?: number;
}

export interface FolderRow {
  library: string;
  library_name?: string;
  path: string;
  name: string;
  description?: string;
  files: number;
  size_bytes: number;
  newest_at?: string | null;
  new: number;
  may_change: boolean;
}

export interface FilePerson {
  /** Somebody whose address is not known. */
  id?: string;
  library: string;
  email: string;
  name: string;
  persona?: string;
  persona_name?: string;
  responsible?: string;
  files: number;
  size_bytes: number;
  newest_at?: string | null;
  new: number;
  may_change: boolean;
}

/** Everything that lists files, folders or libraries. */
export const FILES = ["resources", "files"];

export function useLibraries() {
  return useQuery({ queryKey: [...FILES, "libraries"], queryFn: () => apiFetch<{ items: LibraryRow[] }>("/resources/libraries").then((r) => r.items) });
}

/** The folders directly inside one, or with words those at any depth. Without a library: in all of them, which needs words. */
export function useFolders({ library, path = "", q = "" }: { library: string; path?: string; q?: string }, enabled = true) {
  const asked = new URLSearchParams({ ...(library && { library }), ...(path && { path }), ...(q && { q }) });
  return useQuery({
    queryKey: [...FILES, "folders", asked.toString()],
    queryFn: ({ signal }) => apiFetch<{ items: FolderRow[]; folder?: FolderRow; total: number }>(`/resources/folders?${asked}`, { signal }),
    enabled: enabled && (library !== "" || q !== ""),
  });
}

/** Which part of all files a list is of. */
export interface FilesIn {
  library?: string;
  path?: string;
  /** Only the files in the folder itself, not those further down. */
  direct?: boolean;
}

const pathOf = ({ library, path, direct }: FilesIn, base = "/resources/list") => {
  const part = new URLSearchParams({ ...(library && { library }), ...(path && { path }), ...(direct && { direct: "true" }) });
  return part.size ? `${base}?${part}` : base;
};

export function useFileList(state: ListState, where: FilesIn, enabled = true) {
  return useServerList<FileRow, { removed_filters?: string[] }>({ queryKey: [...FILES, "list"], people: ["person", "shared_by"], enabled, countsApart: true, ...askTerms(pathOf(where), state) });
}

/** The files whose words fit, for a picker. */
export const findFiles = (text: string, signal?: AbortSignal) =>
  apiFetch<{ items: FileRow[]; total: number }>(`/resources/list?${new URLSearchParams({ ...(text ? { q: text } : { sort: "-changed" }), per_page: "50" })}`, { signal });

export function useFilePeople(of: "outside" | "colleagues", state: ListState, enabled = true) {
  return useServerList<FilePerson>({ queryKey: [...FILES, "people"], path: `/resources/people?of=${of}`, state, enabled });
}

const NO_LIST: ListState = { q: "", filters: {}, sort: null, flipped: [], page: 1, layout: "rows", view: null };

/** Where a file stands in the list it was opened from. */
export function useFilePlace(id: string, where: FilesIn, state: ListState | null) {
  const asked = askTerms(pathOf(where, `/resources/${encodeURIComponent(id)}/place`), { ...(state ?? NO_LIST), page: 1 });
  const query = listQuery(asked.state);
  const path = query ? `${asked.path}${asked.path.includes("?") ? "&" : "?"}${query}` : asked.path;
  return useQuery({ queryKey: [...FILES, "place", path], queryFn: () => apiFetch<ListPlace>(path), enabled: state !== null });
}

export interface FileShareSpec {
  shared_with_email?: string;
  shared_with_persona?: string;
  permission: string;
}

export type FileBulk =
  | { action: "share"; shares: FileShareSpec[] }
  | { action: "add_to_project"; project_ids: string[] }
  | { action: "move"; library: string; path: string }
  | { action: "add_tags" | "remove_tags"; tags: string[] }
  | { action: "trash" };

export type FileBulkDone = BulkResult & { undo?: UndoTicket };

export const changeFiles = (ids: string[], { action, ...args }: FileBulk) =>
  apiFetch<FileBulkDone>("/resources/bulk", { method: "POST", body: JSON.stringify({ action, ids, args }) });

/** Reads again everything that shows files. */
export function againFiles(qc: QueryClient) {
  for (const key of ["resources", "library", "projects", "shares", "uses"]) void qc.invalidateQueries({ queryKey: [key] });
}

export function useChangeFiles() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ ids, change }: { ids: string[]; change: FileBulk }) => changeFiles(ids, change),
    onSettled: () => againFiles(qc),
  });
}

/** Takes back a change to many: with its ticket, or out of Trash. */
export const takeBackFiles = (done: FileBulkDone, change: FileBulk): (() => Promise<unknown>) | undefined => {
  if (change.action === "trash") return () => apiFetch("/trash/bulk", { method: "POST", body: JSON.stringify({ action: "restore", ids: done.applied.map((id) => `resource:${id}`) }) });
  const ticket = done.undo;
  return ticket && (() => undoChange(ticket));
};

const AT_ONCE = 200;

/** Every file that matches, up to as many as can be changed at once. */
export async function allFilesThatMatch(state: ListState, where: FilesIn, total: number): Promise<FileRow[]> {
  const asked = askTerms(pathOf(where), state);
  const pages = Array.from({ length: Math.ceil(total / AT_ONCE) }, (_, i) => i + 1);
  const read = await Promise.all(pages.map((page) => apiFetch<{ items: FileRow[] }>(`${asked.path}${asked.path.includes("?") ? "&" : "?"}${listQuery({ ...asked.state, page }, AT_ONCE)}`)));
  return read.flatMap((p) => p.items);
}

/** Whose library it is, by the address in its name: somebody from outside, or for an administrator a colleague. */
export function useFilePerson(library: string, admin: boolean) {
  const who = library.startsWith("user:") ? library.slice("user:".length) : "";
  return useQuery({
    queryKey: [...FILES, "person", who, admin],
    enabled: who !== "",
    queryFn: async () => {
      const from = (of: string) => apiFetch<{ items: FilePerson[] }>(`/resources/people?${new URLSearchParams({ of, q: who })}`).then((r) => r.items.find((p) => p.library === library));
      const [outside, colleague] = await Promise.all([from("outside"), admin ? from("colleagues") : undefined]);
      return { of: outside ? ("outside" as const) : ("colleagues" as const), person: outside ?? colleague ?? null };
    },
  });
}
