import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { basedOn, type UndoTicket } from "@/api/changes";
import type { FilterValue } from "@/api/list";
import { resourceFetchRaw } from "@/api/resources/client";
import { apiFetch } from "../client";
import { PROJECTS, projectPath } from "./projectHeader";

// The knowledge of a project (#3323, #3324): the pages it keeps itself, and
// the ones kept elsewhere that it uses.

export interface PageRow {
  id: string;
  title: string;
  summary?: string;
  tags?: string[];
  parent_page_id?: string;
  /** How far below the top it stands, from 0. */
  depth?: number;
  updated_by?: string;
  updated_at: string;
  version: number;
  /** The place in its text that was found. */
  passage?: string;
  /** Where one that is kept elsewhere has its own page. */
  path?: string;
  /** The pages of Knowledge that it stands under, the top one first. */
  section?: { id: string; title: string }[];
  /** The other project that keeps it. */
  kept_by?: string;
}

export interface OwnPage extends PageRow {
  body: string;
  /** Work items and epics of the project whose text names it. */
  used_by?: { id: string; reference: string; title: string }[];
}

export interface PageList {
  /** In the order they are drawn, each before those under it. */
  own: PageRow[];
  linked: PageRow[];
  /** How many linked ones the reader cannot open. */
  hidden: number;
  brief_page_id?: string;
  pinned_page_id?: string;
  can_write: boolean;
  /** May put the linked ones in order, pin them and take them out. */
  can_arrange: boolean;
}

export interface PageWrite {
  title: string;
  summary: string;
  body: string;
  tags: string[];
  /** The page it stands under, "" at the top. Left out, it stays where it is. */
  under?: string;
}

export interface PageVersion {
  version: number;
  title: string;
  change_summary?: string;
  created_by?: string;
  created_at: string;
  by_agent?: boolean;
  current?: boolean;
}

export interface OldPage extends PageVersion {
  summary?: string;
  body: string;
  tags?: string[];
}

/** Saves a picture for the pages of a project, as a file that the project keeps. */
export async function uploadPicture(project: string, file: File, name: string): Promise<{ id: string }> {
  const form = new FormData();
  for (const [k, v] of Object.entries({ scope: "project", scope_id: project, path: "pictures", display_name: name })) form.set(k, v);
  form.set("file", file);
  const res = await resourceFetchRaw("", { method: "POST", body: form });
  const said = (await res.json().catch(() => ({}))) as { id: string; error?: string; detail?: string };
  if (!res.ok) throw new Error(said.error || said.detail || "The server did not respond.");
  return said;
}

const pagesPath = (project: string, page = "", rest = "") => `${projectPath(project)}/pages${page && `/${encodeURIComponent(page)}`}${rest}`;
const pagesKey = (project: string) => [...PROJECTS, project, "pages"] as const;

export const usePageList = (project: string) =>
  useQuery({ queryKey: [...pagesKey(project), "list", ""], queryFn: () => apiFetch<PageList>(pagesPath(project, "", "/list")) });

export const usePageSearch = (project: string, q: string) =>
  useQuery({
    queryKey: [...pagesKey(project), "list", q],
    queryFn: () => apiFetch<PageList>(pagesPath(project, "", `/list?${new URLSearchParams({ q })}`)),
    enabled: q !== "",
    placeholderData: (was) => was,
  });

/** The tags in use on every page the reader can open, with how many have each. */
export const usePageTags = () =>
  useQuery({
    queryKey: ["knowledge-pages", "tags"],
    queryFn: () => apiFetch<{ filters?: { tag?: FilterValue[] } }>("/knowledge-pages/list?per_page=1").then((l) => l.filters?.tag ?? []),
  });

export const readPage = (project: string, page: string) => apiFetch<OwnPage>(pagesPath(project, page));

export const useOwnPage = (project: string, page: string) =>
  useQuery({ queryKey: [...pagesKey(project), "one", page], queryFn: () => readPage(project, page), enabled: page !== "" });

/** Reads again what a change of the project's pages changes. The brief stands on the Overview too, and a page can be open through a link. */
export function usePagesRefresh(project: string) {
  const qc = useQueryClient();
  return () => Promise.all([pagesKey(project), [...PROJECTS, project, "about"], [...PROJECTS, project, "knowledge"], ["knowledge-page"]].map((queryKey) => qc.invalidateQueries({ queryKey })));
}

export const makePage = (project: string, page: Partial<PageWrite> & { title: string; brief?: boolean }) =>
  apiFetch<OwnPage>(pagesPath(project), { method: "POST", body: JSON.stringify(page) });

export const savePage = (project: string, page: string, version: number, write: PageWrite & { change_summary?: string }) =>
  apiFetch<OwnPage>(pagesPath(project, page), { method: "PUT", headers: basedOn(version), body: JSON.stringify(write) });

/** Before an empty `before` there is nothing: it goes last. */
export const movePage = (project: string, page: string, to: { under: string; before: string }) =>
  apiFetch<unknown>(pagesPath(project, page, "/move"), { method: "POST", body: JSON.stringify(to) });

export const deletePage = (project: string, page: string, below = false) =>
  apiFetch<{ pages: number; moved: string[]; undo?: UndoTicket }>(pagesPath(project, page, below ? "?below=delete" : ""), { method: "DELETE" });

/** The order of the linked pages for everyone, and the one that stands first. */
export interface PageArrangement {
  order: string[];
  pinned: string;
}

export const arrangePages = (project: string, to: PageArrangement) =>
  apiFetch<unknown>(`${projectPath(project)}/page-arrangement`, { method: "PUT", body: JSON.stringify(to) });

/** A change of the pages, after which they are read again before it counts as done. */
export function useChangePages<A, R>(project: string, change: (args: A) => Promise<R>) {
  const refresh = usePagesRefresh(project);
  return useMutation({ mutationFn: change, onSuccess: refresh });
}

export const usePageVersions = (project: string, page: string, offset: number) =>
  useQuery({
    queryKey: [...pagesKey(project), "versions", page, offset],
    queryFn: () => apiFetch<{ versions: PageVersion[]; total: number }>(pagesPath(project, page, `/versions/list?offset=${offset}`)),
    placeholderData: (was) => was,
  });

export const usePageVersion = (project: string, page: string, version: number | null) =>
  useQuery({
    queryKey: [...pagesKey(project), "version", page, version],
    queryFn: () => apiFetch<OldPage>(pagesPath(project, page, `/versions/${version}`)),
    enabled: version !== null,
    staleTime: Infinity,
  });
