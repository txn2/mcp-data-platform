import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { changedSince, type UndoTicket } from "@/api/changes";
import { apiFetch } from "../client";
import { projectPath, PROJECTS } from "./projectHeader";
import { WORK } from "./work";

// The dates of a project: days and ranges that its work is planned around
// (#3592). A sub-project is answered with those of the projects above it that
// the reader opens, each with the project it is changed in.

export interface ProjectDate {
  id: string;
  name: string;
  /** The day, or the first of several. */
  first: string;
  /** The last day of a range. */
  last?: string;
  note?: string;
  /** An epic, a work item or a page of the project that it is about. */
  link?: { kind: "epic" | "work_item" | "page"; id: string; reference?: string; title: string; path: string };
  project: string;
  project_name: string;
  version: number;
}

/** What is left out of a change stays as it is, and "" clears the last day, the note and the link. */
export interface DateInput {
  name: string;
  first: string;
  last?: string;
  note?: string;
  /** What it is about: "epic:<id>", "work_item:<id>" or "page:<id>". Empty for nothing. */
  link?: string;
  base_version?: number;
}

export interface ProjectDates {
  dates: ProjectDate[];
  can_write: boolean;
}

const key = (project: string) => [...PROJECTS, project, "dates"] as const;
const pathOf = (project: string, id = "") => `${projectPath(project)}/dates${id && `/${encodeURIComponent(id)}`}`;

export const useProjectDates = (project: string, enabled = true) => useQuery({ queryKey: key(project), queryFn: () => apiFetch<ProjectDates>(pathOf(project)), enabled });

type Saved = ProjectDate & { undo?: UndoTicket };

export function useDatesRefresh() {
  const qc = useQueryClient();
  return () => Promise.all([qc.invalidateQueries({ queryKey: PROJECTS }), qc.invalidateQueries({ queryKey: WORK })]);
}

/** Adds a date, or changes the one with this id. */
export function useSaveDate(project: string) {
  const refresh = useDatesRefresh();
  return useMutation({
    mutationFn: ({ id = "", input }: { id?: string; input: DateInput }) => apiFetch<Saved>(pathOf(project, id), { method: id ? "PATCH" : "POST", body: JSON.stringify(input) }),
    onSuccess: () => void refresh(),
    onError: (e) => changedSince(e) && void refresh(),
  });
}

export function useRemoveDate(project: string) {
  const refresh = useDatesRefresh();
  return useMutation({
    mutationFn: (id: string) => apiFetch<{ undo?: UndoTicket }>(pathOf(project, id), { method: "DELETE" }),
    onSuccess: () => void refresh(),
  });
}
