import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "../client";
import { PROJECTS, projectPath, sendOnly } from "./projectHeader";
import type { ProjectRole } from "./projects";

// Who is on a project (#3327): the lines of its own team, and those of the
// projects above it, whose teams have access here too.

/** A person by address, or everyone in a persona. */
export interface LineRef {
  email?: string;
  persona?: string;
}

/** The role somebody has here, and the line it comes from. */
export interface Standing {
  role?: ProjectRole;
  persona?: string;
  project_id?: string;
  project_name?: string;
  /** It comes from a project above that the reader cannot open. */
  hidden_above?: boolean;
}

export interface TeamLine extends LineRef {
  role: ProjectRole;
  name?: string;
  added_by?: string;
  added_at?: string;
  /** How many a persona has. */
  people?: number;
  never_signed_in?: boolean;
  /** The persona was deleted. */
  unknown_persona?: boolean;
  /** Another line decides what they may do. */
  counts?: Standing;
}

export interface TeamAbove {
  id?: string;
  name?: string;
  open: boolean;
  lines: TeamLine[];
}

export interface Team {
  own: TeamLine[];
  above: TeamAbove[];
  people: number;
  you: Standing & { named?: boolean; only_lead?: boolean };
}

export interface Shift {
  email: string;
  name?: string;
  now: Standing;
  /** Without a role they no longer get in. */
  then: Standing;
  less?: boolean;
}

/** What a change of the team would do. */
export interface TeamChange {
  /** Those whose role would change, the ones who could do less first. */
  shifts: Shift[];
  total: number;
  adds: number;
  drops: number;
  people: number;
  you?: Shift;
}

export interface TeamEdit {
  set?: (LineRef & { role: ProjectRole })[];
  remove?: LineRef[];
}

const teamKey = (id: string) => [...PROJECTS, id, "team"] as const;

export const useTeam = (id: string) => useQuery({ queryKey: teamKey(id), queryFn: () => apiFetch<Team>(`${projectPath(id)}/team`) });

export const askTeamChange = (id: string, edit: TeamEdit) => apiFetch<TeamChange>(`${projectPath(id)}/members/preview`, { method: "POST", body: JSON.stringify(edit) });

/** What a change would do, asked while it is being put together. */
export const useTeamChange = (id: string, edit: TeamEdit, enabled = true) =>
  useQuery({ queryKey: [...teamKey(id), "change", edit], queryFn: () => askTeamChange(id, edit), enabled, placeholderData: (was) => was, gcTime: 0 });

export const usePersonaPeople = (id: string, persona: string, enabled: boolean) =>
  useQuery({ queryKey: [...PROJECTS, id, "people", persona], queryFn: () => apiFetch<{ people: { email: string; name?: string }[]; total: number }>(`${projectPath(id)}/people?${new URLSearchParams({ persona })}`), enabled });

/** Reads again who is on the project, which its header counts too. */
export function useTeamRefresh(id: string) {
  const qc = useQueryClient();
  return () => Promise.all([teamKey(id), [...PROJECTS, id, "header"], [...PROJECTS, id, "people"], [...PROJECTS, "list"]].map((queryKey) => qc.invalidateQueries({ queryKey })));
}

const refOf = ({ email, persona }: LineRef): LineRef => (email ? { email } : { persona });

/** Adds or changes lines, all of them or none. */
export const setTeam = (id: string, members: (LineRef & { role: ProjectRole })[]) =>
  apiFetch<unknown>(`${projectPath(id)}/members`, { method: "POST", body: JSON.stringify({ members: members.map((m) => ({ ...refOf(m), role: m.role })) }) });

export const takeOffTeam = (id: string, line: LineRef) => sendOnly(`${projectPath(id)}/members?${new URLSearchParams(refOf(line) as Record<string, string>)}`, { method: "DELETE" });

export function useSetTeam(id: string) {
  const refresh = useTeamRefresh(id);
  return useMutation({ mutationFn: (members: (LineRef & { role: ProjectRole })[]) => setTeam(id, members), onSuccess: refresh });
}

export function useTakeOff(id: string) {
  const refresh = useTeamRefresh(id);
  return useMutation({ mutationFn: (line: LineRef) => takeOffTeam(id, line), onSuccess: refresh });
}
