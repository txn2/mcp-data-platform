import { useMutation, useQuery } from "@tanstack/react-query";

import { useServerList } from "@/api/list";
import { apiFetch } from "@/api/portal/client";
import type { ListState } from "@/lib/list";
import { post, put, query, siteKey, sitePath } from "./base";
import type { Site, SiteBranch } from "./site";

// Branches of a site (#3393), and releasing one into the site it came from (#3394).

export interface BranchRow extends SiteBranch {
  name: string;
  description: string;
  owner_email: string;
  releases: number;
  last_release_at?: string;
}

export const useBranchList = (site: string, state: ListState) =>
  useServerList<BranchRow>({ queryKey: [...siteKey(site), "branches", "list"], path: sitePath(site, "/branches/list"), state, people: ["owner"] });

export interface BranchPlan {
  from: "prod" | "dev";
  release: number;
  /** Folders the reader cannot open, so the branch would not have them. */
  left_out: { prefix: string; added_by?: string }[];
}

export const useBranchPlan = (site: string, from: string) =>
  useQuery({ queryKey: [...siteKey(site), "branches", "plan", from], enabled: from !== "empty", retry: false, queryFn: () => apiFetch<BranchPlan>(sitePath(site, `/branches/plan${query({ from })}`)) });

export interface BranchStarted extends Site {
  release: number;
  folders_left_out?: string[];
}

export const useStartBranch = (site: string) =>
  useMutation({ mutationFn: (b: { name: string; description: string; from: string }) => post<BranchStarted>(sitePath(site, "/branches"), b) });

/** A file the original changed since the branch started. */
export interface OriginalChange {
  path: string;
  there: "changed" | "added" | "removed";
  here: "changed" | "unchanged" | "missing" | "still_here" | "same";
}

/** An address of the original the branch has no page for. */
export interface MissingPage {
  page: string;
  /** What the server would choose: the start page when nothing is like it. */
  redirect_to?: string;
  /** A page of the branch with a name like it. */
  similar?: string;
  chosen?: string;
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
  can_release: boolean;
  original_owner: string;
  /** A release in dev of the original that was not promoted yet, and would be replaced. */
  dev_release?: number;
  waiting?: { release: number; note?: string; created_by: string; created_at: string };
  changes: OriginalChange[];
  changes_total: number;
  missing_pages: MissingPage[];
  missing_total: number;
}

export const useBranchCheck = (branch: string, enabled: boolean) =>
  useQuery({ queryKey: [...siteKey(branch), "branch-check"], enabled, retry: false, queryFn: () => apiFetch<BranchCheck>(sitePath(branch, "/branch/check")) });

export interface TakenOver {
  copied: string[];
  removed: string[];
  release: number;
}

/** Takes files of the original into the branch. `replace` also over those the branch changed. */
export const takeOver = (branch: string, b: { paths: string[]; all_unchanged: boolean; replace: boolean }) => post<TakenOver>(sitePath(branch, "/branch/copy"), b);
export const chooseRedirects = (branch: string, redirects: { page: string; to: string }[]) => put(sitePath(branch, "/branch/redirects/chosen"), { redirects });
export const leaveGone = (branch: string, page: string, gone: boolean) => put(sitePath(branch, "/branch/left-gone"), { page, left_gone: gone });

export interface BranchReleased {
  branch: string;
  branch_release: number;
  original: string;
  release: number;
  environment: string;
  address: string;
}

export const useReleaseBranch = (branch: string) =>
  useMutation({ mutationFn: (b: { release: number; note: string }) => post<BranchReleased>(sitePath(branch, "/branch/release"), b) });
