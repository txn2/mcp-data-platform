import { useQuery } from "@tanstack/react-query";
import { resourceFetch } from "@/api/resources/client";
import type { FolderMovePlan, FolderMoveRequest } from "@/api/resources/types";
import { plural } from "./model";
import type { ResourceRoot } from "../scopes";

/** One end of a folder move: a library, and the folder's path in it. */
export interface FolderPlace {
  root: ResourceRoot;
  path: string;
}

function library({ target }: ResourceRoot): { scope: string; scope_id?: string } {
  return target.scope_id ? { scope: target.scope, scope_id: target.scope_id } : { scope: target.scope };
}

/** folderMoveBody is the request moving a folder; one kept in its library names no other. */
export function folderMoveBody(from: FolderPlace, to: FolderPlace): FolderMoveRequest {
  const body: FolderMoveRequest = { ...library(from.root), from: from.path, to: to.path };
  if (to.root.key === from.root.key) return body;
  const target = library(to.root);
  return { ...body, to_scope: target.scope, ...(target.scope_id ? { to_scope_id: target.scope_id } : {}) };
}

/** postFolderMove moves a folder and everything in it, or answers the plan of a dry run. */
export function postFolderMove(body: FolderMoveRequest): Promise<FolderMovePlan> {
  return resourceFetch<FolderMovePlan>("/folders/move", { method: "POST", body: JSON.stringify(body) });
}

/**
 * useFolderMovePlan asks what a move would do before anybody runs it (#3570):
 * its size, the names in its way, the sites that serve the folder and who can
 * open the files. Its key is not under "resources": the plan of a finished
 * move is not read again.
 */
export function useFolderMovePlan(body: FolderMoveRequest, enabled: boolean) {
  return useQuery({
    queryKey: ["folder-move-plan", body],
    queryFn: () => postFolderMove({ ...body, dry_run: true }),
    enabled,
    retry: false,
    staleTime: 0,
    gcTime: 0,
  });
}

/** siteWords names the sites a caller can open and counts the rest, or "" for none. */
export function siteWords({ names, others = 0 }: FolderMovePlan["sites"]): string {
  const parts: string[] = [];
  if (names.length > 0) parts.push(`${names.length === 1 ? "the site" : "the sites"} ${names.join(", ")}`);
  if (others > 0) parts.push(`${plural(others, "site")} you cannot open`);
  return parts.join(" and ");
}

/** The plan a refused move came with, or undefined. */
export function refusedPlan(err: unknown): FolderMovePlan | undefined {
  return (err as { body?: { plan?: FolderMovePlan } } | null)?.body?.plan;
}

/** needsConfirm is whether a move was refused only because a site serves the folder. */
export function needsConfirm(plan: FolderMovePlan | undefined): boolean {
  return !!plan?.confirm && plan.conflict_count === 0;
}
