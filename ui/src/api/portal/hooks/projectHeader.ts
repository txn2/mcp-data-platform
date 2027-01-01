import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { toastWithUndo } from "@/api/changes";
import { apiFetch, apiFetchRaw, ApiError } from "../client";
import type { AttributeGroupView } from "./attributes";
import type { ProjectRole, ProjectStatus } from "./projects";

// What stands above every part of a project (#3316): its name and place, who
// leads it, what the reader may do, and how much of its work is open.

export interface ProjectLead {
  email?: string;
  name?: string;
  /** Set where a persona leads it. */
  persona?: string;
  /** A Lead of a project above, whose name is missing when the reader cannot open that one. */
  inherited?: boolean;
  from?: string;
}

/** One project as every list and the header show it. */
export interface ProjectRow {
  id: string;
  name: string;
  description: string;
  status: ProjectStatus;
  /** The reader's role. Empty for an administrator who is not on the team. */
  role: ProjectRole | "admin" | "";
  /** What its work items are numbered with: OPS in OPS-41. */
  key: string;
  /** The projects above, the top one first. */
  path?: { id: string; name: string }[];
  /** It is in a project the reader cannot open. */
  parent_hidden?: boolean;
  parent_id?: string;
  /** How far the row is indented. */
  level: number;
  /** How many projects are above it. At 2 it takes no sub-project. */
  depth: number;
  leads: ProjectLead[];
  people: number;
  open: number;
  late: number;
  attributes?: AttributeGroupView[];
  created_by: string;
  updated_at: string;
  version?: string;
}

export interface ProjectHeader extends ProjectRow {
  sub_projects: { id: string; name: string; status: ProjectStatus }[];
  /** How many levels the project and those below it take, of three. */
  height: number;
  /** The open topics of its Discussions, and how many have something the reader has not seen (#3597). */
  topics?: { open: number; new: number };
  /** The reader's own place on the team, and the line it comes from. */
  you: {
    role?: string;
    persona?: string;
    project_id?: string;
    project_name?: string;
    /** It comes from a project above that the reader cannot open. */
    hidden_above?: boolean;
    /** The reader's address stands on this team, so they can leave it. */
    named?: boolean;
    only_lead?: boolean;
  };
}

export const projectPath = (id: string) => `/projects/${encodeURIComponent(id)}`;

/** Everything the portal has read about projects is kept under this. */
export const PROJECTS = ["projects"] as const;
export const headerKey = (id: string) => [...PROJECTS, id, "header"] as const;

const REREAD = 30_000;
const LOST = [404, 410];

/** Sends a change that is answered with no body. */
export async function sendOnly(path: string, init: RequestInit): Promise<void> {
  const res = await apiFetchRaw(path, { ...init, headers: { "Content-Type": "application/json", ...(init.headers as Record<string, string>) } });
  if (res.ok) return;
  const body = await res.json().catch(() => ({ detail: res.statusText }));
  throw new ApiError(res.status, body.detail || res.statusText, body);
}

export const useProjectHeader = (id: string) =>
  useQuery({
    queryKey: headerKey(id),
    queryFn: () => apiFetch<ProjectHeader>(`${projectPath(id)}/header`),
    // Others work in it at the same time.
    refetchInterval: (q) => (q.state.error ? false : REREAD),
    retry: (n, e) => n < 2 && !LOST.includes((e as { status?: number }).status ?? 0),
  });

export interface DeletedProject {
  name?: string;
  by?: string;
  at?: string;
}

/** What is known about a project that was deleted, when that is why it cannot be read. */
export function projectDeleted(error: unknown): DeletedProject | null {
  const e = error as { status?: number; body?: { name?: string; deleted_by?: string; deleted_at?: string } } | null;
  return e?.status === 410 ? { name: e.body?.name, by: e.body?.deleted_by, at: e.body?.deleted_at } : null;
}

/** Archives a project, or makes it active again. Either can be taken back with the other. */
export function useArchiveProject(id: string) {
  const qc = useQueryClient();
  const set = (status: ProjectStatus) => apiFetch(projectPath(id), { method: "PATCH", body: JSON.stringify({ status }) });
  const refresh = () => qc.invalidateQueries({ queryKey: PROJECTS });
  return useMutation({
    mutationFn: set,
    onSuccess: async (_, status) => {
      await refresh();
      const [said, other] = status === "archived" ? (["Project archived", "active"] as const) : (["Project restored", "archived"] as const);
      toastWithUndo(said, () => set(other), () => void refresh());
    },
  });
}

/** Takes the reader off the team. Only a Lead can put them back. */
export function useLeaveProject(id: string) {
  return useMutation({ mutationFn: (email: string) => sendOnly(`${projectPath(id)}/members?${new URLSearchParams({ email })}`, { method: "DELETE" }) });
}
