import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { UndoTicket } from "@/api/changes";
import { apiFetch } from "@/api/portal/client";
import { post, siteKey, sitePath } from "./base";
import type { FolderPlace } from "./site";

// The folders of Resources a site shows (#3390), and the pages made from them.

export interface FolderHere extends FolderPlace {
  /** closed: the reader cannot open it, so nothing in it is told. gone: no longer in Resources. */
  state: "open" | "gone" | "closed";
  files?: number;
  examples?: string[];
}

export interface SiteFolder extends FolderHere {
  /** The start of the addresses, such as "/photos/". */
  prefix: string;
  added_by?: string;
  added_at: string;
  /** The environments that show another folder here. */
  own: (FolderHere & { environment: string })[];
}

export interface PageFailure {
  /** The file of the folder it would be made from. */
  record: string;
  line?: number;
  message: string;
  since?: string;
  /** Missing when the reader cannot open the file. */
  resource?: string;
}

export interface PagesMade {
  environment: string;
  files: number;
  pages: number;
  /** Missing until they are made for the first time. */
  made_at?: string;
  updating?: boolean;
  failures: PageFailure[];
}

export interface SiteFolders {
  items: SiteFolder[];
  pages: PagesMade[];
  version: string;
  /** How many folders one site can show. */
  most: number;
}

export type FolderEdit = FolderPlace & { prefix: string };

const foldersKey = (site: string) => [...siteKey(site), "folders"];

export const useSiteFolders = (site: string, enabled = true) =>
  useQuery({
    queryKey: foldersKey(site),
    enabled,
    queryFn: () => apiFetch<SiteFolders>(sitePath(site, "/folders")),
    // The pages are made again after a change, and nothing else says when they are.
    refetchInterval: (q) => (q.state.data?.pages.some((p) => p.updating) ? 3_000 : false),
  });

/** Adds, changes or takes off one folder. The answer is the new list. */
export function useChangeFolders(site: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ what, version, folder }: { what: "add" | "change"; version: string; folder: FolderEdit } | { what: "remove"; version: string; folder: { prefix: string } }) =>
      post<SiteFolders & { undo?: UndoTicket }>(sitePath(site, `/folders/${what}`), folder, version),
    onSuccess: ({ undo: _, ...list }) => qc.setQueryData(foldersKey(site), list),
  });
}
