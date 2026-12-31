import { useQuery } from "@tanstack/react-query";

import { basedOn } from "@/api/changes";
import { resourceFetch, resourceFetchRaw, ResourceApiError } from "@/api/resources/client";
import { fetchZipLink, type DownloadExpiry, type ZipLink } from "@/api/resources/links";
import type { FolderMovePlan, FolderTooLarge, FolderMoveRequest, IndexPolicy, Resource, ResourceUpdate } from "@/api/resources/types";
import { plural } from "@/lib/values";
import { apiFetch } from "../client";
import { changeFiles, FILES, type FileRow } from "./resourceList";

// What is done with one file of Resources, and with the folders files are kept in.

type Scope = Resource["scope"];

/** A library as the routes of files and folders name it. */
export interface LibraryScope {
  scope: Scope;
  scope_id?: string;
}

/** The library "mine" is kept under the id of its owner. */
export function scopeOf(library: string, userID: string): LibraryScope {
  if (library === "mine") return { scope: "user", scope_id: userID };
  const at = library.indexOf(":");
  return at < 0 ? { scope: library as Scope } : { scope: library.slice(0, at) as Scope, scope_id: library.slice(at + 1) };
}

async function sent(path: string, method: string, body: object): Promise<void> {
  const res = await resourceFetchRaw(path, { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  if (res.ok) return;
  const told = (await res.json().catch(() => ({}))) as { error?: string; detail?: string };
  throw new ResourceApiError(res.status, told.error || told.detail || res.statusText, told);
}

export const makeFolder = (at: LibraryScope, path: string) => sent("/folders", "POST", { ...at, path });
export const describeFolder = (at: LibraryScope, path: string, description: string) => sent("/folders/description", "PUT", { ...at, path, description });
export const moveFolder = (move: FolderMoveRequest) => resourceFetch<FolderMovePlan>("/folders/move", { method: "POST", body: JSON.stringify(move) });

/** The folder itself. One that nobody made goes with its last file, so it may be gone already. */
export const dropFolder = (at: LibraryScope, path: string) => sent("/folders", "DELETE", { ...at, path }).catch((e: ResourceApiError) => { if (e.status !== 404) throw e; });

/** The plan of a move that was refused, when that is why. */
export const planOf = (e: unknown) => (e as { body?: { plan?: FolderMovePlan } } | null)?.body?.plan;

/** What can be moved instead, of a folder with more files than one move carries. */
export const tooLargeOf = (e: unknown) => (e as { body?: { too_large?: FolderTooLarge } } | null)?.body?.too_large;

/** What a move of a folder would do, asked before it is made. */
export function useFolderPlan(move: FolderMoveRequest | null) {
  return useQuery({ queryKey: ["folder-move-plan", move], queryFn: () => moveFolder({ ...move!, dry_run: true }), enabled: move !== null, retry: false, staleTime: 0, gcTime: 0 });
}

/** The most files that one change takes. */
export const MOST = 500;
const PAGE = 200;

/** Every file in a folder and further down, for a change to all of them. */
export async function filesUnder(library: string, path: string): Promise<FileRow[]> {
  const out: FileRow[] = [];
  for (let page = 1; ; page++) {
    const { items, total } = await apiFetch<{ items: FileRow[]; total: number }>(`/resources/list?${new URLSearchParams({ library, path, page: String(page), per_page: String(PAGE) })}`);
    if (total > MOST) throw new Error(`The folder has ${plural(total, "file")}. The limit is ${MOST} at once`);
    out.push(...items);
    if (items.length === 0 || out.length >= total) return out;
  }
}

/** Moves the files of folders to Trash, and takes the folders away. */
export async function trashFolder(library: string, at: LibraryScope, path: string): Promise<string[]> {
  const files = await filesUnder(library, path);
  const { applied, skipped } = files.length ? await changeFiles(files.map((f) => f.id), { action: "trash" }) : { applied: [], skipped: [] };
  if (skipped.length) throw new Error(`${skipped.length} files could not be processed: ${skipped[0]!.reason}`);
  await dropFolder(at, path);
  return applied;
}

export type FileUpdate = ResourceUpdate & { index?: IndexPolicy };

export const updateFile = (id: string, update: FileUpdate, based?: string) =>
  resourceFetch<Resource>(`/${encodeURIComponent(id)}`, { method: "PATCH", body: JSON.stringify(update), headers: based ? basedOn(based) : undefined });

/** Moves one file to Trash. A site that shows it is named by a 409, until the person agrees. */
export async function trashFile(id: string, force = false): Promise<void> {
  const res = await resourceFetchRaw(`/${encodeURIComponent(id)}${force ? "?force=true" : ""}`, { method: "DELETE" });
  if (res.ok) return;
  const told = (await res.json().catch(() => ({}))) as { error?: string; detail?: string };
  throw new ResourceApiError(res.status, told.detail || told.error || res.statusText, told);
}

/** Tells that the reader has opened a file: it is no longer new. */
export const markOpened = (id: string) => apiFetch(`/resources/${encodeURIComponent(id)}/opened`, { method: "POST" });

export interface EndedShare {
  name?: string;
  ended_by?: string;
  ended_at: string;
}

/** Who stopped sharing a file with the reader, and when. */
export function useEndedShare(id: string, enabled: boolean) {
  return useQuery({ queryKey: ["shares", "ended", id], queryFn: () => apiFetch<EndedShare>(`/resources/${encodeURIComponent(id)}/ended-share`), enabled, retry: false });
}

/** One link to several files and folders as a ZIP file. */
export const zipLink = (selection: LibraryScope & { path: string; ids: string[]; folders: string[]; expires: DownloadExpiry }): Promise<ZipLink> => fetchZipLink(selection);

interface KeptUnder {
  scope_id: string;
  email?: string;
}

/**
 * The library of a person as the routes of folders name it: under the id they
 * sign in with, where the lists give their address.
 */
export function usePersonScope(email: string, admin: boolean) {
  return useQuery({
    queryKey: ["resources", admin ? "people" : "external-folders"],
    queryFn: () => resourceFetch<{ people?: KeptUnder[]; folders?: KeptUnder[] }>(admin ? "/people" : "/external-folders"),
    enabled: email !== "",
    select: (d) => (d.people ?? d.folders ?? []).find((p) => p.email?.toLowerCase() === email.toLowerCase() || p.scope_id === email)?.scope_id,
  }).data;
}

const NAMED = 1000;

type At = { library: string; path: string };

/** The names of the files in a folder, each with the folders between. Null when there are too many to read. */
async function namesIn({ library, path }: At, direct: boolean): Promise<string[] | null> {
  const names: string[] = [];
  for (let page = 1; ; page++) {
    const { items, total } = await apiFetch<{ items: FileRow[]; total: number }>(`/resources/list?${new URLSearchParams({ library, path, page: String(page), per_page: String(PAGE), ...(direct && { direct: "true" }) })}`);
    if (total > NAMED) return null;
    names.push(...items.map((f) => (f.path && f.path !== path ? `${f.path.slice(path ? path.length + 1 : 0)}/${f.filename}` : f.filename)));
    if (items.length === 0 || names.length >= total) return names;
  }
}

/**
 * The names of the files in a folder and further down, to tell which of those
 * that are to be uploaded are there. With too many further down, it is those
 * in the folder itself. With too many there as well, the server still makes a
 * new version of one that is.
 */
export function useNamesIn(at: At) {
  return useQuery({
    queryKey: [...FILES, "names", at.library, at.path],
    enabled: at.library !== "",
    staleTime: 0,
    queryFn: async () => (await namesIn(at, false)) ?? (await namesIn(at, true)) ?? [],
  });
}
