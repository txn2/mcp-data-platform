import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch, apiFetchRaw, ApiError } from "../client";
import type { Site } from "./sites";

// Branches of a site (#2893): a separate site started from another one's
// files, and released into it. Re-exported by ./sites.

const one = (site: string) => `/sites/${encodeURIComponent(site)}`;
const json = (method: string, body: unknown) => ({ method, body: JSON.stringify(body) });

/** What a site is a branch of, and how that stands. */
export interface SiteBranch {
  original_id: string;
  original: string;
  started_from: "prod" | "dev" | "empty";
  /** The original's release it started from; 0 when the original had none. */
  start_release: number;
  status: "open" | "released" | "closed";
  /** For a released one, its release and the original's release it became. */
  released?: number;
  original_release?: number;
  created_by: string;
  created_at: string;
  ended_by?: string;
  ended_at?: string;
}

/** A branch as its original lists it. */
export interface SiteBranchSummary extends SiteBranch {
  name: string;
  description: string;
  owner_email: string;
  /** The releases published to it since it started. */
  releases: number;
}

export interface BranchChange {
  path: string;
  /** What happened to the file on the original since the branch started. */
  there: "changed" | "added" | "removed";
  /** What the branch holds of it. */
  here: "changed" | "unchanged" | "missing" | "still_here" | "same";
}

export interface MissingPage {
  page: string;
  /** The page suggested for a redirect, "" when none fits. */
  redirect_to: string;
  left_gone: boolean;
}

export interface BranchCheck {
  branch: string;
  branch_release: number;
  original: string;
  start_release: number;
  original_release: number;
  original_environment: string;
  started_at: string;
  /** The release of the original's dev when it is newer than the one compared; absent otherwise. */
  dev_release?: number;
  changes: BranchChange[];
  changes_total: number;
  missing_pages: MissingPage[];
  missing_total: number;
}

/** What releasing a branch answers. */
export interface BranchReleased {
  branch: string;
  branch_release: number;
  original: string;
  release: number;
  environment: string;
  address: string;
  status: string;
}

/** What copying the original's changes into a branch answers (#3083). */
export interface BranchCopied {
  branch: string;
  original: string;
  original_release: number;
  /** The branch's release that holds the copy, served in its dev. */
  release: number;
  copied: string[];
  removed: string[];
  address: string;
}

export interface BranchCopyBody {
  paths?: string[];
  all_unchanged?: boolean;
  replace?: boolean;
}

/** copyable reports whether a change can be copied without replacing what the branch changed: Copy all takes these. */
export function copyable(x: BranchChange): boolean {
  return x.here === "unchanged" || x.here === "missing" || x.here === "still_here";
}

/** canChange reports whether the caller may change a site's files and releases: they manage it, and it is not a branch that was released or closed. */
export function canChange(site: Pick<Site, "permissions" | "branch">): boolean {
  return site.permissions.manage && !branchEnded(site);
}

/** branchEnded reports whether a site is a branch that was released or closed, which is read-only. */
export function branchEnded(site: Pick<Site, "branch">): boolean {
  return !!site.branch && site.branch.status !== "open";
}

/** A site's branches, newest first, for someone who manages it. */
export function useSiteBranches(site: string, enabled = true) {
  return useQuery({
    queryKey: ["sites", site, "branches"],
    enabled,
    queryFn: () => apiFetch<{ branches: SiteBranchSummary[] }>(`${one(site)}/branches`),
  });
}

/** An open branch compared with its original as it is now. */
export function useBranchCheck(site: string, enabled = true) {
  return useQuery({
    queryKey: ["sites", site, "branch-check"],
    enabled,
    retry: false,
    queryFn: () => apiFetch<BranchCheck>(`${one(site)}/branch/check`),
  });
}

/** Every site's reads: a branch's writes change two sites and the list. */
function useInvalidateSites() {
  const qc = useQueryClient();
  return () => qc.invalidateQueries({ queryKey: ["sites"] });
}

export interface StartBranchBody {
  name: string;
  description: string;
  from: SiteBranch["started_from"];
}

export function useStartBranch(site: string) {
  const invalidate = useInvalidateSites();
  return useMutation({
    mutationFn: (b: StartBranchBody) => apiFetch<Site & { folders_left_out: string[] }>(`${one(site)}/branches`, json("POST", b)),
    onSuccess: invalidate,
  });
}

/** Copies the original's current version of files it changed into the branch's dev, as one release. */
export function useCopyIntoBranch(site: string) {
  const invalidate = useInvalidateSites();
  return useMutation({
    mutationFn: (b: BranchCopyBody) => apiFetch<BranchCopied>(`${one(site)}/branch/copy`, json("POST", b)),
    onSuccess: invalidate,
  });
}

export function useAddBranchRedirects(site: string) {
  const invalidate = useInvalidateSites();
  return useMutation({
    mutationFn: (redirects: { page: string; to: string }[]) => apiFetch<{ release: { number: number } }>(`${one(site)}/branch/redirects`, json("POST", { redirects })),
    onSuccess: invalidate,
  });
}

export function useLeavePageGone(site: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (b: { page: string; left_gone: boolean }) => {
      const res = await apiFetchRaw(`${one(site)}/branch/left-gone`, json("PUT", b));
      if (res.ok) return;
      const body = await res.json().catch(() => ({}));
      throw new ApiError(res.status, body.detail ?? body.error ?? res.statusText);
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ["sites", site, "branch-check"] }),
  });
}

export function useReleaseBranch(site: string) {
  const invalidate = useInvalidateSites();
  return useMutation({
    mutationFn: (b: { release: number; note: string }) => apiFetch<BranchReleased>(`${one(site)}/branch/release`, json("POST", b)),
    onSuccess: invalidate,
  });
}

export function useCloseBranch(site: string) {
  const invalidate = useInvalidateSites();
  return useMutation({ mutationFn: () => apiFetch<{ status: string }>(`${one(site)}/branch/close`, { method: "POST" }), onSuccess: invalidate });
}
