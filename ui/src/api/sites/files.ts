import { keepPreviousData, useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { UndoTicket } from "@/api/changes";
import { ApiError, apiFetch, apiFetchRaw } from "@/api/portal/client";
import { post, put, query, siteKey, sitePath } from "./base";
import type { Site } from "./site";

// The files of dev (#3388) and the text of one of them (#3389). Each change
// makes a release on the one the person saw, and is refused when there is a
// newer one.

export interface SiteFile {
  path: string;
  name: string;
  sha256: string;
  content_type: string;
  size: number;
  changed_at?: string;
  changed_by?: string;
  changed_in?: number;
  /** The release that changed it last is deleted: it was then, or earlier. */
  before?: boolean;
}

export interface FolderView {
  release: number;
  path: string;
  can_change: boolean;
  folders: { name: string; path: string; files: number }[];
  items: SiteFile[];
  total: number;
  per_page: number;
}

const filesKey = (site: string) => [...siteKey(site), "files"] as const;

export type FileSort = "name" | "-changed" | "-size" | "kind";

export const useFileFolder = (site: string, path: string, sort: FileSort, page: number, enabled = true) =>
  useQuery({
    queryKey: [...filesKey(site), "folder", path, sort, page],
    queryFn: () => apiFetch<FolderView>(sitePath(site, `/files/folder${query({ path, environment: "dev", sort: sort === "name" ? undefined : sort, page: page > 1 ? page : undefined, per_page: 100 })}`)),
    enabled,
    placeholderData: keepPreviousData,
  });

/** One file of dev, or null when it is not there. */
export const useFileRow = (site: string, path: string) => {
  const at = path.lastIndexOf("/") + 1;
  return useQuery({
    queryKey: [...filesKey(site), "row", path],
    queryFn: async () => {
      const view = await apiFetch<FolderView>(sitePath(site, `/files/folder${query({ path: path.slice(0, at), environment: "dev", q: path.slice(at), per_page: 200 })}`));
      return { release: view.release, file: view.items.find((f) => f.path === path) ?? null };
    },
  });
};

/** The folders of a site to put a file in, by a part of their name in the folder that is typed. */
export const readFolder = (site: string, path: string) => apiFetch<FolderView>(sitePath(site, `/files/folder${query({ path, environment: "dev", per_page: 1 })}`));

export interface FoundFiles {
  release: number;
  names: SiteFile[];
  names_total: number;
  /** Lines of text, as they stand in the file. */
  lines: { path: string; line: number; text: string }[];
  lines_total: number;
  /** Files too large to look into. */
  skipped: number;
  next?: number;
}

export const useFileSearch = (site: string, q: string) =>
  useInfiniteQuery({
    queryKey: [...filesKey(site), "search", q],
    queryFn: ({ pageParam, signal }) => apiFetch<FoundFiles>(sitePath(site, `/files/search${query({ q, environment: "dev", offset: pageParam || undefined })}`), { signal }),
    initialPageParam: 0,
    getNextPageParam: (last) => last.next,
    enabled: q !== "",
    placeholderData: keepPreviousData,
  });

export interface FileUses {
  pages: { path: string; address: string; title?: string }[];
  total: number;
}

/** The pages that use a file, or a folder when it ends in "/". */
export const useFileUses = (site: string, path: string, enabled = true) =>
  useQuery({ queryKey: [...filesKey(site), "uses", path], queryFn: () => apiFetch<FileUses>(sitePath(site, `/files/uses${query({ path, environment: "dev" })}`)), enabled });

/** Reads the newest release of dev, to put a change on top of it. */
export function useNewestRelease(site: string) {
  const qc = useQueryClient();
  return async () => (await qc.fetchQuery({ queryKey: [...siteKey(site), "detail"], queryFn: () => apiFetch<Site>(sitePath(site)) })).environments[0]?.release ?? 0;
}

/** What a save makes of the pages. */
export interface Saved {
  release?: { number: number };
  outputs?: { added?: string[]; changed?: string[]; removed?: string[]; truncated?: boolean };
  outputs_changed?: number;
  warnings?: { file?: string; line?: number; message: string }[];
  /** For files that were uploaded. */
  undo?: UndoTicket;
}

export const useUploadFiles = (site: string) =>
  useMutation({
    mutationFn: async (b: { files: File[]; folder: string; base: number; note: string }) => {
      const form = new FormData();
      form.set("base", String(b.base));
      form.set("folder", b.folder);
      form.set("note", b.note);
      for (const f of b.files) form.append("files", f);
      const res = await apiFetchRaw(sitePath(site, "/files"), { method: "POST", body: form });
      const body = await res.json().catch(() => ({}));
      if (!res.ok) throw new ApiError(res.status, body.detail ?? body.error ?? res.statusText, body);
      return body as Saved;
    },
  });

export interface Moved {
  release?: number;
  files: number;
  links: number;
  redirects?: { from: string; to: string }[];
  undo?: UndoTicket;
}
export const useMoveFile = (site: string) => useMutation({ mutationFn: (b: { from: string; to: string; base: number; redirect: boolean; note: string }) => post<Moved>(sitePath(site, "/files/move"), b) });
export const useRemoveFile = (site: string) => useMutation({ mutationFn: (b: { path: string; base: number; note: string }) => post<{ release: number; files: number; undo?: UndoTicket }>(sitePath(site, "/files/remove"), b) });

export interface FileText {
  environment: string;
  release: number;
  path: string;
  content_type: string;
  body: string;
}

/** The text of a file in dev. It is not read again by itself: a person is writing in it. */
export const useFileText = (site: string, path: string, enabled: boolean) =>
  useQuery({ queryKey: [...siteKey(site), "file-text", path], queryFn: () => apiFetch<FileText>(sitePath(site, `/file${query({ path })}`)), enabled, staleTime: Infinity, gcTime: 0, retry: false, refetchOnWindowFocus: false });
export const readFileText = (site: string, path: string) => apiFetch<FileText>(sitePath(site, `/file${query({ path })}`));

export interface FileSave {
  path: string;
  content: string;
  base: number;
  note?: string;
}
export const saveFile = (site: string, b: FileSave) => put<Saved>(sitePath(site, "/file"), b);
/** What saving would do. Nothing is stored. */
export const tryFile = (site: string, b: FileSave) => put<Saved>(sitePath(site, "/file"), { ...b, dry_run: true });

export interface MakingFailure {
  file?: string;
  line?: number;
  message: string;
}
export interface FilePreview {
  /** Missing when no page uses the file. */
  page?: { path: string; address: string; title?: string };
  html?: string;
  scripts?: boolean;
  /** How many styles, pictures and fonts of the page are not in html. */
  left_out?: number;
  /** The change takes the page away. */
  deleted?: boolean;
  failures?: MakingFailure[];
}

/** The page with a text that is not saved. */
export const useFilePreview = (site: string, path: string, content: string, page: string, enabled: boolean) =>
  useQuery({
    queryKey: [...siteKey(site), "file-preview", path, page, content],
    queryFn: ({ signal }) => apiFetch<FilePreview>(sitePath(site, "/files/preview"), { method: "POST", body: JSON.stringify({ path, content, page: page || undefined }), signal }),
    enabled,
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
    placeholderData: keepPreviousData,
  });

