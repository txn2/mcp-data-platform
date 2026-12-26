import { useMutation, useQuery } from "@tanstack/react-query";

import type { UndoTicket } from "@/api/changes";
import { apiFetch } from "@/api/portal/client";
import type { PickItem } from "@/lib/picker";
import { formatBytes } from "@/lib/format";
import { sayWhen } from "@/lib/values";
import { post, query, siteKey, sitePath } from "./base";
import type { SiteJob } from "./jobs";
import { libraryName } from "./resourceFolders";

// Making a release from files that already exist (#3383), or by copying a
// website (#3379).

export interface UploadedFile {
  path: string;
  sha256: string;
  size: number;
}

interface Some {
  total: number;
  /** The first 200. */
  first: string[];
}

/** What a release of these files would change, and which of them the server needs. */
export interface Compared {
  /** The release of dev it was compared with, 0 for none. */
  release: number;
  files: number;
  bytes: number;
  new: Some;
  changed: Some;
  same: number;
  /** Files of that release the new one would not have. */
  missing: Some;
  has_start: boolean;
  /** The first 200 of problems_total. */
  problems: { path?: string; reason: string }[];
  problems_total: number;
  send: string[];
}

export const compareFiles = (site: string, files: UploadedFile[]) => post<Compared>(sitePath(site, "/uploads/compare"), { files });

export const sendFile = (site: string, sha256: string, file: Blob, signal: AbortSignal) =>
  apiFetch<void>(sitePath(site, `/uploads/${sha256}`), { method: "PUT", body: file, signal, headers: { "Content-Type": "application/octet-stream" } });

export const publishUploads = (site: string, files: UploadedFile[], note: string, source: string) => post<SiteJob>(sitePath(site, "/uploads/publish"), { files, note, source });

export interface PublishFrom {
  note: string;
  /** A .zip file in Resources, by its id. */
  archive?: string;
  from_bucket?: { connection: string; bucket: string; prefix?: string };
}
export const usePublishFrom = (site: string) => useMutation({ mutationFn: (b: PublishFrom) => post<SiteJob>(sitePath(site, "/publish"), b) });

interface ResourceRow {
  id: string;
  name: string;
  filename: string;
  library: string;
  library_name?: string;
  path?: string;
  size_bytes: number;
  updated_at: string;
}

export async function searchArchives(q: string): Promise<{ items: PickItem[]; total: number }> {
  const { items, total } = await apiFetch<{ items: ResourceRow[]; total: number }>(`/resources/list?${new URLSearchParams({ q: q.trim() ? `${q.trim()} .zip` : ".zip", "f.kind": "other", sort: "-updated_at" })}`);
  const zips = items.filter((r) => r.filename.toLowerCase().endsWith(".zip"));
  return { total, items: zips.map((r) => ({ id: r.id, name: r.name || r.filename, detail: `${formatBytes(r.size_bytes)}, ${sayWhen(new Date(r.updated_at), new Date())}`, group: libraryName(r.library, r.library_name) })) };
}

const source = (site: string, rest: string) => apiFetch<{ items: string[]; more?: boolean }>(sitePath(site, `/sources/${rest}`));

export const useSourceConnections = (site: string) =>
  useQuery({ queryKey: [...siteKey(site), "sources"], queryFn: () => apiFetch<{ items: { name: string; description: string }[] }>(sitePath(site, "/sources/connections")) });
export const useSourceBuckets = (site: string, connection: string) =>
  useQuery({ queryKey: [...siteKey(site), "sources", connection], enabled: connection !== "", retry: false, queryFn: () => source(site, `buckets${query({ connection })}`) });

/** Folders of a bucket. What is typed opens the folder before its last "/". */
export async function searchBucketFolders(site: string, connection: string, bucket: string, text: string): Promise<{ items: PickItem[] }> {
  const typed = text.trim().replace(/^\/+/, "");
  const at = typed.lastIndexOf("/") + 1;
  const { items } = await source(site, `folders${query({ connection, bucket, prefix: typed.slice(0, at), starts: typed.slice(at) })}`);
  return { items: items.map((id) => ({ id, name: id })) };
}

export interface CopyWebsite {
  url: string;
  note: string;
}
export const useCopyWebsite = (site: string) => useMutation({ mutationFn: (b: CopyWebsite) => post<SiteJob>(sitePath(site, "/copy"), { ...b, environment: "dev" }) });

export const usePortalForms = (site: string) => useQuery({ queryKey: [...siteKey(site), "forms"], queryFn: () => apiFetch<{ forms: string[] }>(sitePath(site, "/forms")) });

/** Puts forms of the portal in the place of the ones on copied pages. Each time is a new release of dev. */
export const useReplaceForms = (site: string) =>
  useMutation({ mutationFn: (b: { base: number; forms: Record<string, string> }) => post<{ release: number; files: number; undo?: UndoTicket }>(sitePath(site, "/forms/replace"), b) });
