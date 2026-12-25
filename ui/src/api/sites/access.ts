import { queryOptions, useMutation, useQuery } from "@tanstack/react-query";

import type { UndoTicket } from "@/api/changes";
import { useServerList } from "@/api/list";
import { apiFetch } from "@/api/portal/client";
import type { ListState } from "@/lib/list";
import { post, query, siteKey, sitePath } from "./base";

// Who can open a site, and who can manage it (#3396), and sharing it (#3387).

export type SiteLevel = "view" | "manage";

/** One way a person has access. */
export interface AccessWay {
  kind: "owner" | "administrator" | "person" | "persona" | "team" | "organization";
  level: SiteLevel;
  environments: string[];
  persona?: string;
  project_id?: string;
  project_name?: string;
  role?: string;
}

export interface AccessEntry extends AccessWay {
  email?: string;
  granted_by?: string;
  granted_at?: string;
  /** The account cannot sign in any more. */
  closed?: boolean;
  external?: boolean;
  not_signed_in?: boolean;
  /** How many people a team, a persona or the organization is. */
  people?: number;
  /** The other ways this person has access. */
  also?: AccessWay[];
}

/** Who a change is about: one of them is set. */
export interface AccessTarget {
  email?: string;
  persona?: string;
  project?: string;
  organization?: true;
}

export const targetOf = (e: AccessEntry): AccessTarget => {
  if (e.kind === "persona") return { persona: e.persona };
  if (e.kind === "team") return { project: e.project_id };
  return e.kind === "organization" ? { organization: true } : { email: e.email };
};
export const idOfEntry = (e: AccessEntry) => `${e.kind}:${e.email ?? e.persona ?? e.project_id ?? ""}`;

const access = (site: string) => [...siteKey(site), "access"];

export const useAccessList = (site: string, state: ListState) => useServerList<AccessEntry>({ queryKey: [...access(site), "list"], path: sitePath(site, "/access/list"), state });

export interface PersonAccess {
  email: string;
  /** "" without access. */
  level: SiteLevel | "";
  environments: string[];
  reasons: AccessWay[];
}
export const personAccess = (site: string, email: string) => queryOptions({ queryKey: [...access(site), "person", email], enabled: email !== "", queryFn: () => apiFetch<PersonAccess>(sitePath(site, `/access/person${query({ email })}`)) });

export const useTeamPeople = (site: string, project: string, enabled: boolean) =>
  useQuery({ queryKey: [...access(site), "team", project], enabled, queryFn: () => apiFetch<{ items: { email: string; role: string }[]; total: number }>(sitePath(site, `/access/team${query({ project })}`)) });

export interface AccessLoss {
  environments: string[];
  /** How many people can open nothing of the site any more, and how many still can. */
  lose: number;
  keep: number;
  /** For one person: the ways that are left. */
  reasons?: AccessWay[];
}
export const useAccessLoss = (site: string, e: AccessEntry) =>
  useQuery({ queryKey: [...access(site), "without", idOfEntry(e)], retry: false, queryFn: () => apiFetch<AccessLoss>(sitePath(site, `/access/without${query({ kind: e.kind, id: e.email ?? e.persona ?? e.project_id })}`)) });

export const useChangeAccess = (site: string) =>
  useMutation({ mutationFn: (b: AccessTarget & { level: SiteLevel; environments: string[] }) => post<{ item: AccessEntry; undo?: UndoTicket }>(sitePath(site, "/access/change"), b) });
export const useRemoveAccess = (site: string) => useMutation({ mutationFn: (b: AccessTarget) => post<{ undo?: UndoTicket }>(sitePath(site, "/access/remove"), b) });

/** The projects of the site, whose team can be given access. */
export const useSiteProjects = (site: string) =>
  useQuery({ queryKey: ["sites", site, "projects-of"], queryFn: () => apiFetch<{ projects: { id: string; name: string; people?: number }[] }>(sitePath(site, "/team-grants")) });

export interface ShareWith {
  emails: string[];
  personas: string[];
  project: string;
  level: SiteLevel;
  environments: string[];
  notify: boolean;
  message: string;
}
export interface SharedItem {
  kind: "person" | "persona" | "team";
  id: string;
  ok: boolean;
  error?: string;
  level?: SiteLevel;
  not_signed_in?: boolean;
  /** An email was sent. */
  told?: boolean;
}
export const useShareSite = (site: string) => useMutation({ mutationFn: (b: ShareWith) => post<{ items: SharedItem[]; undo?: UndoTicket }>(sitePath(site, "/access/share"), b) });
