import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { basedOn } from "@/api/changes";
import { apiFetch } from "../client";
import { PROJECTS, projectPath, sendOnly, type ProjectRow } from "./projectHeader";
import type { Shift } from "./projectTeam";

// What a project is called, where it belongs, what it is related to, and how
// it ends (#3328).

export interface ProjectChange {
  name?: string;
  description?: string;
  /** Empty to stand on its own. */
  parent?: string;
}

/** What it is changed to, based on what was read. Without a version it takes a change back. */
export const changeProject = (id: string, change: ProjectChange, version?: string) => apiFetch<unknown>(projectPath(id), { method: "PATCH", headers: basedOn(version), body: JSON.stringify(change) });

/** A person, or everyone in a persona, with the project their line is in. */
export interface MovedLine {
  email?: string;
  name?: string;
  persona?: string;
  people?: number;
  project?: string;
}

export interface MovePreview {
  in?: MovedLine[];
  out?: MovedLine[];
  /** Some lose access through a project the reader cannot open. They are not counted. */
  out_hidden?: boolean;
  adds: number;
  drops: number;
  people: number;
  you?: Shift;
}

/** Who would get in and who no longer, before a project is moved. "" is on its own. */
export const useMovePreview = (id: string, parent: string | null) =>
  useQuery({
    queryKey: [...PROJECTS, id, "move", parent],
    queryFn: () => apiFetch<MovePreview>(`${projectPath(id)}/move-preview?${new URLSearchParams({ parent: parent! })}`),
    enabled: parent !== null,
    retry: false,
  });

export const setWorkKey = (id: string, key: string) => apiFetch<{ key: string }>(`${projectPath(id)}/work-key`, { method: "PUT", body: JSON.stringify({ key }) });

/** Another project that numbers its work with this key. Two may, so it is said and not refused. */
export const useKeyUsedBy = (id: string, key: string) =>
  useQuery({
    queryKey: [...PROJECTS, "key", key],
    queryFn: () => apiFetch<{ items: ProjectRow[] }>(`/projects/list?${new URLSearchParams({ q: key, per_page: "200" })}`),
    enabled: key !== "",
    select: ({ items }) => items.find((p) => p.key === key && p.id !== id),
  }).data;

export interface Relation {
  other: string;
  /** What this project says of the other. */
  label: string;
  /** What the other says of this one. */
  label_other?: string;
}

export const relate = (id: string, relation: Relation) => sendOnly(`${projectPath(id)}/relations`, { method: "POST", body: JSON.stringify(relation) });
export const unrelate = (id: string, other: string) => sendOnly(`${projectPath(id)}/relations/${encodeURIComponent(other)}`, { method: "DELETE" });
export const deleteProject = (id: string) => sendOnly(projectPath(id), { method: "DELETE" });

/** Changes something about the project, then reads again what shows it. */
export function useProjectChange<V>(send: (v: V) => Promise<unknown>) {
  const qc = useQueryClient();
  const refresh = () => qc.invalidateQueries({ queryKey: PROJECTS });
  return { ...useMutation({ mutationFn: send, onSuccess: refresh }), refresh };
}
