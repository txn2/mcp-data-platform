import { keepPreviousData, useInfiniteQuery, useQuery } from "@tanstack/react-query";

import { listQuery, useServerList, type ServerList } from "@/api/list";
import { apiFetch, apiFetchRaw } from "@/api/portal/client";
import type { ListState } from "@/lib/list";
import { useDebounced } from "@/lib/useDebounced";
import { post, query, siteKey, sitePath } from "./base";
import type { ReleaseChanges } from "./environments";

// The releases of a site (#3391), one of them (#3392), and what differs
// between two (#3384).

export interface ReleaseRow {
  number: number;
  note: string;
  created_by: string;
  created_at: string;
  by_agent?: boolean;
  /** Missing for the first one. */
  changes?: ReleaseChanges;
  files: number;
  bytes: number;
  base?: number;
  /** Where its files came from, for people who manage the site. */
  origin?: { kind: "website" | "branch" | "site"; name: string; release?: number };
  /** The environments it is online in. */
  served_in: string[];
  /** The environments that keep its files, to go back to it. */
  kept_by: string[];
  /** When its files will be deleted, and by whose limit. */
  leaving?: { at: string; environment?: string; keeps?: number };
  /** When its files were deleted. */
  deleted?: string;
  /** The environments with a picture of it. */
  pictures: string[];
  /** The first file of it that a search found, for people who manage the site. */
  match?: string;
}

const releases = (site: string) => [...siteKey(site), "releases"];
const releasePath = (site: string, number: number, rest = "") => sitePath(site, `/releases/${number}${rest}`);

export const useReleaseList = (site: string, state: ListState) =>
  useServerList<ReleaseRow, { online: ReleaseRow[] }>({ queryKey: [...releases(site), "list"], path: sitePath(site, "/releases/list"), state, people: ["person"] });

/** Releases to choose from, by a number, a note or a person. */
export const findReleases = (site: string, q: string) => apiFetch<ServerList<ReleaseRow>>(sitePath(site, `/releases/list${query({ q, "f.state": "kept", per_page: 30 })}`));

export type ReleaseFacts = ReleaseRow & { place: { position: number; total: number; previous?: string; next?: string } };

/** One release, and its place in the list it was opened from. */
export const useReleaseFacts = (site: string, number: number, state: ListState) =>
  useQuery({
    queryKey: [...releases(site), number, "facts", listQuery(state)],
    queryFn: () => apiFetch<ReleaseFacts>(releasePath(site, number, `/facts${listQuery(state) ? `?${listQuery(state)}` : ""}`)),
    retry: (tries, e) => (e as { status?: number }).status !== 404 && tries < 1,
    placeholderData: keepPreviousData,
  });

export interface ReleaseMove {
  environment: string;
  from_release: number;
  to_release: number;
  action: string;
  actor: string;
  decided_by?: string;
  detail?: string;
  /** The environment is gone. */
  removed?: boolean;
  created_at: string;
}
export interface ReleaseDetail {
  deployments: ReleaseMove[];
  warnings?: { file: string; line?: number; message: string }[];
}
export const useReleaseMoves = (site: string, number: number) =>
  useQuery({ queryKey: [...releases(site), number, "detail"], queryFn: () => apiFetch<ReleaseDetail>(releasePath(site, number)) });

export type FileChange = "added" | "changed" | "deleted";

export interface ChangedFile {
  path: string;
  change: FileChange;
  content_type?: string;
  size: number;
  size_before?: number;
}
export type ChangesPage = ServerList<ChangedFile> & { from: number; to: number; redirects_added: number; redirects_removed: number };

/** What `to` changes in `from`, or in the release before it. Read a page at a time. */
export function useReleaseChanges(site: string, to: number, from: number | undefined, asked: { q: string; change: FileChange | "" }, enabled = true) {
  const q = useDebounced(asked.q.trim(), 250);
  return useInfiniteQuery({
    queryKey: [...releases(site), to, "changes", from ?? "before", q, asked.change],
    enabled,
    initialPageParam: 1,
    queryFn: ({ pageParam }) => apiFetch<ChangesPage>(releasePath(site, to, `/changes/list${query({ from, q, "f.change": asked.change, page: pageParam })}`)),
    getNextPageParam: (last) => (last.page * last.per_page < last.total ? last.page + 1 : undefined),
    placeholderData: keepPreviousData,
    retry: false,
  });
}

export interface ReleaseFile {
  path: string;
  content_type?: string;
  size: number;
}
export const useReleaseFiles = (site: string, number: number, asked: { q: string; sort: string }) => {
  const q = useDebounced(asked.q.trim(), 250);
  return useInfiniteQuery({
    queryKey: [...releases(site), number, "files", q, asked.sort],
    initialPageParam: 1,
    queryFn: ({ pageParam }) => apiFetch<ServerList<ReleaseFile>>(releasePath(site, number, `/files/list${query({ q, sort: asked.sort, page: pageParam })}`)),
    getNextPageParam: (last) => (last.page * last.per_page < last.total ? last.page + 1 : undefined),
    placeholderData: keepPreviousData,
    retry: false,
  });
};

export interface ReleaseRedirect {
  from: string;
  to: string;
  status: number;
}
export const useReleaseRedirects = (site: string, number: number, asked: string) => {
  const q = useDebounced(asked.trim(), 250);
  return useInfiniteQuery({
    queryKey: [...releases(site), number, "redirects", q],
    initialPageParam: 1,
    queryFn: ({ pageParam }) => apiFetch<ServerList<ReleaseRedirect>>(releasePath(site, number, `/redirects/list${query({ q, page: pageParam })}`)),
    getNextPageParam: (last) => (last.page * last.per_page < last.total ? last.page + 1 : undefined),
    placeholderData: keepPreviousData,
    retry: false,
  });
};

/** A file that is not in a release: where it was last. */
export interface GoneFile {
  path: string;
  /** 0: in no release that is kept. */
  last_in: number;
  deleted_in?: number;
  deleted_by?: string;
  deleted_at?: string;
}
export const useGoneFile = (site: string, number: number, path: string, enabled: boolean) =>
  useQuery({ queryKey: [...releases(site), number, "gone", path], enabled, queryFn: () => apiFetch<GoneFile>(releasePath(site, number, `/gone${query({ path })}`)) });

/** The text of a file as it was in a release, "" where the release did not have it. */
export const useTextIn = (site: string, number: number, path: string, enabled = true) =>
  useQuery({ queryKey: [...releases(site), number, "text", path], enabled, retry: false, staleTime: Infinity, queryFn: ({ signal }) => (number ? readSiteFile(site, number, path, signal).then(textOf) : "") });

async function textOf(answer: Response): Promise<string> {
  if (!answer.ok) throw Object.assign(new Error("The file could not be read."), { status: answer.status });
  return answer.text();
}

/** The picture of a release, as it was online in one environment. */
export const releasePicture = (site: string, number: number, environment: string) => `/api/v1/portal${releasePath(site, number, `/picture${query({ environment })}`)}`;
/** A file of a release, for a picture or a download. */
export const releaseFileAddress = (site: string, number: number, path: string) => `/api/v1/portal${sitePath(site, `/file/content${query({ path, release: number })}`)}`;
/** The bytes of a file of a release, or of the one in dev. */
export const readSiteFile = (site: string, number: number, path: string, signal?: AbortSignal) => apiFetchRaw(sitePath(site, `/file/content${query({ path, release: number || undefined })}`), { signal });
export const releaseDownload = (site: string, number: number, source: boolean) => `/api/v1/portal${releasePath(site, number, `/download${query({ source: source || undefined })}`)}`;

export interface Exported {
  files: number;
  bytes: number;
  resource?: { resource_id: string; filename: string; path?: string; size_bytes?: number };
  /** Pages that are made from folders of Resources, which no release holds. */
  left_out?: { pages: number; content_folders: string[] };
  /** A site shows the folder it was saved in. */
  served?: boolean;
}
/** Makes the .zip and keeps it in the files of the reader. */
export const exportRelease = (site: string, number: number, b: { path: string; filename: string; rendered: boolean }) => post<Exported>(releasePath(site, number, "/export"), b);

export interface OpenedFile {
  type: string;
  size: number;
  /** Missing where it is no text, or too much of it. */
  text?: string;
}
/** A file as it was in a release. Its text is read only when a person can read it here. */
export const useFileIn = (site: string, number: number, path: string, isText: (path: string, type: string) => boolean, most: number) =>
  useQuery({
    queryKey: [...releases(site), number, "opened", path],
    retry: false,
    staleTime: Infinity,
    queryFn: async ({ signal }): Promise<OpenedFile> => {
      const answer = await readSiteFile(site, number, path, signal);
      if (!answer.ok) throw Object.assign(new Error("The file could not be read."), { status: answer.status });
      const type = answer.headers.get("Content-Type") ?? "";
      const size = Number(answer.headers.get("Content-Length")) || 0;
      if (!isText(path, type) || size > most) {
        void answer.body?.cancel();
        return { type, size };
      }
      const text = await answer.text();
      return { type, size: text.length, text: text.length > most ? undefined : text };
    },
  });
