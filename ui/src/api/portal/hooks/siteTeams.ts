import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch, apiFetchRaw, ApiError } from "../client";

// A site's grants to a project's team (#2910): read by someone who manages
// the site, made and removed on the team-grants routes. Re-exported by ./sites.

const one = (site: string) => `/sites/${encodeURIComponent(site)}`;
const json = (method: string, body: unknown) => ({ method, body: JSON.stringify(body) });

/** useInvalidate refreshes everything read for the site: its access, and its team grants. */
function useInvalidate(site: string) {
  const qc = useQueryClient();
  return () => qc.invalidateQueries({ queryKey: ["sites", site] });
}

async function noContent(path: string, method: string) {
  const res = await apiFetchRaw(path, { method });
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    throw new ApiError(res.status, body.detail ?? body.error ?? res.statusText);
  }
}

/** A site's grant to a project's team (#2910). */
export interface TeamGrant {
  project_id: string;
  /** "" when the reader does not see the project: the portal says "A project's team". */
  project_name: string;
  level: "manage" | "view";
  /** The environments a view grant opens; empty is every private environment. */
  environments: string[];
  granted_by: string;
  created_at: string;
  /** The people and personas the team names, sent only to a reader who sees the project. */
  people: string[];
  personas: string[];
  people_count: number;
  persona_count: number;
}

export interface TeamGrantList {
  grants: TeamGrant[];
  /** The projects linking the site that a new grant may name. */
  projects: { id: string; name: string }[];
}

const teamKey = (site: string) => ["sites", site, "team-grants"] as const;

/** A site's team grants, for someone who manages it; refused for anyone else. */
export function useSiteTeamGrants(site: string, enabled = true) {
  return useQuery({
    queryKey: teamKey(site),
    enabled,
    retry: false,
    queryFn: () => apiFetch<TeamGrantList>(`${one(site)}/team-grants`),
  });
}

export interface TeamGrantBody {
  project: string;
  level: "manage" | "view";
  environments: string[];
}

export function useGrantTeam(site: string) {
  const invalidate = useInvalidate(site);
  return useMutation({
    mutationFn: ({ project, ...b }: TeamGrantBody) => apiFetch<TeamGrant>(`${one(site)}/team-grants/${encodeURIComponent(project)}`, json("PUT", b)),
    onSuccess: invalidate,
  });
}

export function useRevokeTeam(site: string) {
  const invalidate = useInvalidate(site);
  return useMutation({
    mutationFn: (project: string) => noContent(`${one(site)}/team-grants/${encodeURIComponent(project)}`, "DELETE"),
    onSuccess: invalidate,
  });
}
