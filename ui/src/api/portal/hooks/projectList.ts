import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useServerList, type ServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import type { Findable } from "@/lib/listSearch";
import { apiFetch } from "../client";
import type { AttributeChanges, AttributeType } from "./attributes";
import { PROJECTS, projectPath, sendOnly, type ProjectRow } from "./projectHeader";
import type { Project } from "./projects";

// The list of projects (#3315) and starting a new one.

/** An attribute that the listed things have: a filter, a column and an order by the name `a:<group>.<attribute>`. */
export interface ListedAttribute {
  name: string;
  label: string;
  group: string;
  type: AttributeType;
  show_in_lists?: boolean;
  /** How many have it. */
  held: number;
  /** It is asked for with two ends, and not value by value. */
  range?: boolean;
  unit?: string;
  currency?: string;
}

export interface WithAttributes {
  attributes?: ListedAttribute[];
  /** Attributes in the address that no longer exist. The list was read without them. */
  removed_filters?: string[];
}

export const useProjectList = (state: ListState) => useServerList<ProjectRow, WithAttributes>({ queryKey: PROJECTS, path: "/projects/list", state, found });

const found = (p: ProjectRow): Findable => ({
  names: [p.name, p.key],
  text: [p.description, ...p.leads.map((l) => l.persona), ...(p.attributes ?? []).flatMap((g) => g.attributes).flatMap((a) => a.values).filter((v) => !v.hidden).map((v) => v.text)],
  owners: p.leads.map((l) => ({ address: l.email, name: l.name })),
});

/** The same list without a search or a filter, read for its counts. */
export const useAllProjects = (enabled: boolean) =>
  useQuery({ queryKey: [...PROJECTS, "list", "counts"], queryFn: () => apiFetch<ServerList<ProjectRow>>("/projects/list?per_page=1"), enabled });

export const findProjects = (q: string, signal?: AbortSignal) =>
  apiFetch<ServerList<ProjectRow>>(`/projects/list?${new URLSearchParams({ "f.status": "active", q, per_page: "50" })}`, { signal });

/** The projects right below one, the archived ones among them. */
export const useSubProjects = (id: string, enabled = true) =>
  useQuery({ queryKey: [...PROJECTS, "list", "below", id], queryFn: () => apiFetch<ServerList<ProjectRow>>(`/projects/list?${new URLSearchParams({ "f.parent": id, sort: "name", per_page: "200" })}`), enabled });

export interface NewProject {
  name: string;
  description: string;
  parent?: string;
  attributes?: AttributeChanges;
}

export function useStartProject() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (p: NewProject) => apiFetch<Project>("/projects", { method: "POST", body: JSON.stringify(p) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: PROJECTS }),
  });
}

/** Takes back a project that was just started. */
export const dropProject = (id: string) => sendOnly(projectPath(id), { method: "DELETE" });
