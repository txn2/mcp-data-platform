import { useMutation, useQuery } from "@tanstack/react-query";

import type { UndoTicket } from "@/api/changes";
import { apiFetch } from "@/api/portal/client";
import type { ApprovalRequest } from "@/api/portal/hooks/approvals";
import { environmentPath, post, put, query, send, siteKey, sitePath } from "./base";
import type { EnvironmentStatus, MayRelease, Site } from "./site";

// The environments of a site (#3381), their settings (#3382), and moving a
// release from one to the next and back (#3384).

export interface FolderChange {
  prefix: string;
  /** Only the prefix: the site's own folder is used again. */
  scope?: string;
  scope_id?: string;
  folder?: string;
  content?: boolean;
}

export interface EnvironmentChange {
  status?: EnvironmentStatus;
  message?: string;
  back_at?: string;
  redirect_to?: string;
  keep_path?: boolean;
  reason?: string;
  after?: string;
  rename_to?: string;
  internal_view?: boolean;
  access?: "platform" | "application";
  who_may_release?: MayRelease;
  requires_approval?: false;
  /** A number, "0" for all, "default". */
  keep_releases?: string;
  shared_cache_seconds?: number;
  media?: FolderChange[];
}

export interface EnvironmentChanged {
  site: Site;
  /** "awaiting_approval" while an administrator has to agree. */
  status: string;
  approval?: ApprovalRequest;
  version?: string;
  undo?: UndoTicket;
}

export const waits = (answer: { status?: string }) => answer.status === "awaiting_approval";

export function useChangeEnvironment(site: string) {
  return useMutation({
    mutationFn: ({ name, version, ...change }: EnvironmentChange & { name: string; version?: string }) =>
      put<EnvironmentChanged>(environmentPath(site, name), change, version),
  });
}

export const removeEnvironment = (site: string, name: string) => send("DELETE", environmentPath(site, name));
export const setMainEnvironment = (site: string, environment: string) => put<Site>(sitePath(site, "/main-environment"), { environment });

export interface Moved {
  environment: string;
  release: number;
  address?: string;
  status: string;
  approval?: ApprovalRequest;
  undo?: UndoTicket;
}

export const usePromote = (site: string) =>
  useMutation({ mutationFn: (b: { from: string; to: string; release: number; reason?: string }) => post<Moved>(sitePath(site, "/promote"), b) });

export const rollBack = (site: string, environment: string, release: number) => post<Moved>(sitePath(site, "/rollback"), { environment, release });
export const useRollBack = (site: string) =>
  useMutation({ mutationFn: (b: { environment: string; release: number }) => rollBack(site, b.environment, b.release) });

export interface ReleaseChanges {
  added: number;
  changed: number;
  removed: number;
  size_change: number;
}

export interface EarlierRelease {
  number: number;
  note: string;
  created_by: string;
  created_at: string;
  by_agent?: boolean;
  changes?: ReleaseChanges;
  files: number;
  bytes: number;
  /** When it was online here. */
  served_at: string;
  /** How many files change back. */
  files_back?: number;
  default?: boolean;
}

export interface Earlier {
  items: EarlierRelease[];
  total: number;
  /** How many more there were, whose files are gone. */
  deleted: number;
  /** 0 is all of them. */
  keeps: number;
}

/** The releases that were online here before, the newest first. */
export const useEarlier = (site: string, environment: string, limit: number) =>
  useQuery({
    queryKey: [...siteKey(site), "earlier", environment, limit],
    queryFn: () => apiFetch<Earlier>(environmentPath(site, environment, `/earlier${query({ offset: 0, limit })}`)),
    placeholderData: (before) => before,
  });
