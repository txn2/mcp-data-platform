import { keepPreviousData, useMutation, useQuery } from "@tanstack/react-query";

import type { UndoTicket } from "@/api/changes";
import { apiFetch } from "@/api/portal/client";
import type { ApprovalRequest } from "@/api/portal/hooks/approvals";
import { post, send, siteKey, sitePath } from "./base";

// One site (#3380): what it is, its environments, who may do what, and the
// facts the server works out beside it.

/** Where every change lands first. */
export const DEV = "dev";
export const PROD = "prod";

export type EnvironmentStatus = "online" | "offline" | "redirect";
export type MayRelease = "anyone" | "people";

export interface FolderPlace {
  scope: string;
  scope_id?: string;
  folder: string;
  /** Its files are made into pages. */
  content: boolean;
}

export interface ServedFolder extends FolderPlace {
  prefix: string;
  /** This environment has its own one here. */
  own: boolean;
}

export interface SiteEnvironment {
  name: string;
  /** 0 while nothing was released here. */
  release: number;
  requires_approval: boolean;
  who_may_release: MayRelease;
  /** Its domains that anyone can open. */
  public_domains: string[];
  /** Everybody in the organization can open it. */
  internal_view: boolean;
  /** Who signs visitors in: the portal, or the application that uses it. */
  access?: "platform" | "application";
  /** 0 keeps all of them. */
  keep_releases: number;
  keep_releases_default: boolean;
  releases_kept: number;
  folders?: ServedFolder[];
  shared_cache_seconds?: number;
  status?: EnvironmentStatus;
  message?: string;
  back_at?: string;
  redirect_to?: string;
  keep_path?: boolean;
  status_changed_by?: string;
  status_changed_at?: string;
  /** Why the last try to draw its picture failed. The picture before it can still be there. */
  tile_failure?: string;
  /** When the picture there is was drawn. */
  tile_drawn_at?: string;
  /** Somebody asked for a new picture, and it is not there yet. */
  tile_asked?: boolean;
  /** What does not fit between it and the application that uses it. */
  warning?: string;
  /** What its application lacks for a release that is promoted here now. */
  promote_warning?: string;
  application?: { id: string; name: string };
}

export interface SiteDomain {
  hostname: string;
  environment?: string;
  public: boolean;
  primary?: boolean;
  mode?: "serve" | "redirect";
  redirects_to?: string;
}

export interface SiteBranch {
  /** The site it was made from. Its name is missing when the reader cannot open it. */
  original_id: string;
  original?: string;
  original_release?: number;
  started_from: "prod" | "dev" | "empty";
  start_release: number;
  status: "open" | "released" | "closed";
  released?: number;
  created_by: string;
  created_at: string;
  ended_by?: string;
  ended_at?: string;
}

export interface Site {
  id: string;
  name: string;
  description: string;
  owner_email: string;
  /** The environment the main address opens, "" for none. */
  main_environment: string;
  environments: SiteEnvironment[];
  created_by: string;
  created_at: string;
  /** Where visitors find it, "" for nowhere yet. */
  address: string;
  more_domains?: number;
  /** Where people reach each environment. */
  addresses: Record<string, string>;
  /** The address each environment has by itself. */
  pages_addresses: Record<string, string>;
  /** Why the environments have no address of their own. */
  address_note?: string;
  domains: SiteDomain[];
  permissions: { manage: boolean; own: boolean; delete: boolean };
  environment_name_room?: number;
  applications?: { id: string; name: string; environments: string[] }[];
  branch?: SiteBranch;
}

export interface EnvironmentFacts {
  name: string;
  version: string;
  changed_by?: string;
  changed_at?: string;
  release?: { number: number; note?: string; created_by?: string; created_at: string; files: number };
  /** How far it is behind the environment before it. */
  behind?: { of: string; releases: number; files?: number };
  /** Only for people who manage the site. */
  openers?: { people: number; teams: number; personas: number };
}

export interface SiteFacts {
  version: string;
  environments: EnvironmentFacts[];
  max_environments: number;
  releases: number;
  internal_people?: number;
}

export function useSite(site: string, enabled = true) {
  return useQuery({
    queryKey: [...siteKey(site), "detail"], queryFn: () => apiFetch<Site>(sitePath(site)), enabled,
    // A picture that was asked for is shown as soon as it is there.
    refetchInterval: (q) => (q.state.data?.environments.some((e) => e.tile_asked) ? 3000 : false),
  });
}

/** Answers "not found" also to somebody who can open nothing of the site. */
export function useSiteFacts(site: string, enabled = true) {
  return useQuery({ queryKey: [...siteKey(site), "facts"], queryFn: () => apiFetch<SiteFacts>(sitePath(site, "/facts")), enabled });
}

export const environmentOf = (site: Pick<Site, "environments">, name: string) => site.environments.find((e) => e.name === name);
/** The one a release comes from. */
export function environmentBefore(site: Pick<Site, "environments">, name: string): SiteEnvironment | undefined {
  const i = site.environments.findIndex((e) => e.name === name);
  return i > 0 ? site.environments[i - 1] : undefined;
}
export function environmentAfter(site: Pick<Site, "environments">, name: string): SiteEnvironment | undefined {
  const i = site.environments.findIndex((e) => e.name === name);
  return i < 0 ? undefined : site.environments[i + 1];
}
export const statusOf = (e: Pick<SiteEnvironment, "status">): EnvironmentStatus => e.status ?? "online";
/** A branch that was released or closed can only be read. */
export const isReadOnly = (site: Pick<Site, "branch">) => site.branch !== undefined && site.branch.status !== "open";
export const mayChange = (site: Site) => site.permissions.manage && !isReadOnly(site);

/** The picture of an environment. Its address changes with the release, and with each new picture where `drawn` says when it was made. */
export const pictureOf = (site: string, environment: string, release: number, drawn?: string) =>
  `/api/v1/portal/sites/${encodeURIComponent(site)}/environments/${encodeURIComponent(environment)}/tile?r=${release}${drawn ? `&d=${encodeURIComponent(drawn)}` : ""}`;

export const useNewPicture = (site: string) => useMutation({ mutationFn: (environment: string) => post(`${sitePath(site)}/environments/${encodeURIComponent(environment)}/tile`) });

/** What a name becomes, and why it cannot be used. */
export interface NameCheck {
  input: string;
  name: string;
  addresses: Record<string, string>;
  environment_name_room: number;
  refusal?: string;
}

export function useNameCheck(input: string) {
  const name = input.trim();
  return useQuery({
    queryKey: ["sites", "check-name", name],
    queryFn: () => post<NameCheck>("/sites/check-name", { name }),
    enabled: name !== "",
    staleTime: 30_000,
    placeholderData: keepPreviousData,
  });
}

export interface SiteChange {
  version?: string;
  description?: string;
  owner_email?: string;
  keep_previous_owner?: boolean;
}

/** What it changes about the site itself. The answer's version is what the next change is based on. */
export const useChangeSite = (site: string) =>
  useMutation({ mutationFn: ({ version, ...change }: SiteChange) => send<{ version: string; undo?: UndoTicket }>("PATCH", sitePath(site), change, version) });

export const deleteSite = (site: string) => send("DELETE", sitePath(site));

/** One wish that waits for an administrator, or that one decided about. */
export interface SiteRequest {
  id: string;
  kind: "promote" | "redirect" | "folder" | "public_domain" | "application_sign_in";
  status: "pending" | "approved" | "denied";
  environment?: string;
  release?: number;
  redirect_to?: string;
  keep_path?: boolean;
  folders?: string[];
  domain?: string;
  reason?: string;
  requested_by: string;
  requested_at: string;
  decided_by?: string;
  decided_at?: string;
  comment?: string;
}

export function useSiteRequests(site: string, enabled = true) {
  return useQuery({ queryKey: [...siteKey(site), "requests"], queryFn: () => apiFetch<{ items: SiteRequest[] }>(sitePath(site, "/requests")), enabled });
}

const requestPath = (site: string, id: string, rest: string) => sitePath(site, `/requests/${encodeURIComponent(id)}/${rest}`);
export const carryOut = (site: string, id: string) => post<SiteRequest>(requestPath(site, id, "carry-out"));
export const hideRequest = (site: string, id: string, hidden: boolean) => send(hidden ? "PUT" : "DELETE", requestPath(site, id, "hidden"));
export const decideRequest = (id: string, approve: boolean, comment: string) =>
  post<ApprovalRequest>(`/approvals/${encodeURIComponent(id)}/decide`, { decision: approve ? "approve" : "deny", comment });
