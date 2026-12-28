import { keepPreviousData, useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { bulk, type UndoTicket } from "@/api/changes";
import { useServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import { apiFetch } from "../client";
import { headerKey, projectPath, PROJECTS } from "./projectHeader";
import type { ProjectRole, ProjectStatus } from "./projects";

// A project's epics and work items (#3259, #3260), its archived work items
// (#3575), and the reader's own work across projects (#3261). The server decides what each reader is shown: every
// list, count and total holds only projects the reader opens at that moment,
// and a project or reference they cannot open answers 404 like one that does
// not exist. Nothing here filters for access.

export type WorkState = "backlog" | "todo" | "blocked" | "closed";
export type WorkOutcome = "done" | "dropped";
export type EpicStatus = "open" | "closed" | "active" | "archived";

/** The states of a work item, in the board's order. */
export const WORK_STATES: WorkState[] = ["backlog", "todo", "blocked", "closed"];

export interface WorkRef {
  id: string;
  reference: string;
  title: string;
  due?: string;
  state?: WorkState;
  assignee?: string;
  /** archived marks a work item that is in the archive. */
  archived?: boolean;
}

export interface WorkChange {
  action: string;
  actor: string;
  agent: boolean;
  from: string;
  to: string;
  at: string;
}

export interface WorkCounts {
  total: number;
  open: number;
  closed: number;
  closed_lately: number;
  late: number;
  blocked: number;
}

export interface Epic {
  id: string;
  reference: string;
  number: number;
  project: string;
  project_name: string;
  title: string;
  text?: string;
  version: number;
  owner?: string;
  perpetual: boolean;
  status: EpicStatus;
  due?: string;
  late: boolean;
  sub_project?: { id: string; name: string; status: string };
  counts: WorkCounts;
  at_risk: WorkRef[];
  created_by: string;
  created_at: string;
  updated_at: string;
  portal_url?: string;
  history?: WorkChange[];
  /** The items that a close moved to another epic. */
  moved?: string[];
}

export interface WorkItem {
  id: string;
  reference: string;
  number: number;
  project: string;
  project_name: string;
  epic: string;
  epic_reference: string;
  epic_title: string;
  title: string;
  text?: string;
  /** version rises with every change; a change sent with an older base_version is refused. */
  version: number;
  state: WorkState;
  /** rank is where the item stands in its column, lowest first. */
  rank: number;
  blocked_reason?: string;
  blocked_by?: WorkRef;
  outcome?: WorkOutcome;
  assignee?: string;
  assignee_off_team?: boolean;
  due?: string;
  late: boolean;
  state_at: string;
  /** archived_at is set on an archived item, which is only read until it is restored. */
  archived_at?: string;
  archived_by?: string;
  created_by: string;
  created_at: string;
  updated_at: string;
  portal_url?: string;
  history?: WorkChange[];
  /** The items that this one blocks. */
  waiting?: WorkRef[];
}

export interface Board {
  project: string;
  key: string;
  can_write: boolean;
  /** can_archive is whether the reader archives and restores work items: a Lead. */
  can_archive: boolean;
  epics: Epic[];
  items: WorkItem[];
  poll_seconds: number;
  /** closed_hidden is how many older closed items the filters would show, left out unless closed=all. */
  closed_hidden: number;
  /** hidden is how many of the board's items the filters leave out. */
  hidden: number;
}

/** The items changed, and the ones left as they were with why. */
export interface ArchiveResult {
  items: WorkItem[];
  refused: { ref: string; reason: string }[];
  undo?: UndoTicket;
}

/** The work items closed before a day: how many there are, or how many were archived. */
export interface Clearing {
  closed_before: string;
  count: number;
  archived: boolean;
  undo?: UndoTicket;
}

/** One epic or one work item: exactly one of the two is set. */
export interface WorkView {
  epic?: Epic;
  work_item?: WorkItem;
}

/** The reader's open work: `due` counts what is late or due today. */
export interface MyWorkCount {
  open: number;
  late: number;
  due: number;
}

export interface NewItem {
  epic?: string;
  title: string;
  text?: string;
  assignee?: string;
  due?: string;
}

/** A new epic: dated, open until it is closed, or ongoing, with no due date. */
export interface NewEpic {
  title: string;
  text?: string;
  ongoing?: boolean;
  owner?: string;
  due?: string;
}

/** A change: a field left out is kept, an empty string clears it. */
export interface WorkPatch {
  title?: string;
  text?: string;
  /** The version the change is based on. The save is refused when somebody else saved since. */
  base_version?: number;
  state?: WorkState;
  blocked_reason?: string;
  blocked_by?: string;
  outcome?: WorkOutcome;
  assignee?: string;
  epic?: string;
  /** Puts an item beside another one of its column, one of the two. */
  before?: string;
  after?: string;
  status?: EpicStatus;
  owner?: string;
  sub_project?: string;
  due?: string;
  /** Where the open items of an epic go when it is closed, and how many the reader was shown. */
  move_open_to?: string;
  open?: number;
}

const POLL_SECONDS = 15;
/** The key of everything about epics and work items. */
export const WORK = ["work"] as const;
const boardKey = (project: string) => [...WORK, project, "board"] as const;
const gone = (e: unknown) => (e as { status?: number }).status === 404;
const twice = (n: number, e: unknown) => n < 2 && !gone(e);
const post = (body: unknown): RequestInit => ({ method: "POST", body: JSON.stringify(body) });

/**
 * A project's board. It is read again every few seconds while the page is in
 * view, so that what others move is seen. A hidden tab does not ask.
 */
export function useBoard(project: string, whole = false) {
  return useQuery({
    queryKey: [...boardKey(project), whole],
    queryFn: () => apiFetch<Board>(`${projectPath(project)}/work${whole ? "?closed=all" : ""}`),
    placeholderData: keepPreviousData,
    refetchInterval: (q) => (q.state.data?.poll_seconds || POLL_SECONDS) * 1000,
    refetchIntervalInBackground: false,
    retry: twice,
  });
}

export const readWork = (project: string, ref: string) => apiFetch<WorkView>(`${projectPath(project)}/work/${encodeURIComponent(ref)}`);

export function useWork(project: string, ref: string, enabled = true) {
  return useQuery({
    queryKey: [...WORK, project, "one", ref],
    queryFn: () => readWork(project, ref),
    enabled,
    // Others change it while it is read.
    refetchInterval: (q) => (q.state.error ? false : POLL_SECONDS * 1000),
    refetchIntervalInBackground: false,
    retry: twice,
  });
}

/** What a work item said in one of its versions. */
export const readWorkVersion = (id: string, version: string) => apiFetch<{ title: string; body: string }>(`/knowledge-pages/${encodeURIComponent(id)}/versions/${encodeURIComponent(version)}`);

export interface TeamPerson {
  email: string;
  name?: string;
  role?: ProjectRole;
}

/** Everyone work can be given to, also those on the team through a persona. */
export const useProjectPeople = (project: string, enabled = true) =>
  useQuery({ queryKey: [...PROJECTS, project, "people"], queryFn: () => apiFetch<{ people: TeamPerson[]; total: number }>(`${projectPath(project)}/people`), enabled, staleTime: 60_000 });

interface WorkProjects {
  /** The projects the rows are in, and what the reader may do there. */
  projects: Record<string, { name: string; status: ProjectStatus; can_write: boolean; can_archive: boolean }>;
}

/** The work items of a project, or the ones in its archive. */
export const useWorkList = (project: string, state: ListState, { archived = false, ...more }: { archived?: boolean; perPage?: number; enabled?: boolean } = {}) =>
  useServerList<WorkItem, WorkProjects>({ queryKey: [...WORK, project, "list"], path: `${projectPath(project)}/work/list${archived ? "?archived=true" : ""}`, state, people: [], ...more });

/** The work items of every project the reader opens. */
export const useAllWork = (state: ListState, more: { perPage?: number; enabled?: boolean } = {}) =>
  useServerList<WorkItem, WorkProjects>({ queryKey: [...WORK, "all"], path: "/work/list", state, refetchInterval: POLL_SECONDS * 4000, ...more });

/** The open work items of a project that fit some words. */
export const findWork = (project: string, text: string, signal?: AbortSignal) => {
  const q = new URLSearchParams([["per_page", "30"], ...["backlog", "todo", "blocked"].map((s) => ["f.state", s]), ...(text ? [["q", text]] : [])]);
  return apiFetch<{ items: WorkItem[]; total: number }>(`${projectPath(project)}/work/list?${q}`, { signal });
};

/** Puts a changed item where it is shown, so that the page has it before the next read. */
function putItem(qc: QueryClient, x: WorkItem) {
  qc.setQueriesData<Board>({ queryKey: boardKey(x.project) }, (b) => b && { ...b, items: b.items.map((i) => (i.id === x.id ? { ...i, ...x } : i)).sort((p, q) => p.rank - q.rank) });
}

/** A change of a project's work: its lists, its board, and the numbers beside its tabs. */
export function useWorkRefresh() {
  const qc = useQueryClient();
  return (project: string) => Promise.all([qc.invalidateQueries({ queryKey: WORK }), qc.invalidateQueries({ queryKey: headerKey(project) })]);
}

export const patchWork = (project: string, ref: string, patch: WorkPatch) => apiFetch<WorkView>(`${projectPath(project)}/work/${encodeURIComponent(ref)}`, { method: "PATCH", body: JSON.stringify(patch) });

export interface WorkSave {
  project: string;
  ref: string;
  patch: WorkPatch;
}

/** Changes an epic or a work item. What came back is shown before the lists are read again. */
export function useChangeWork() {
  const qc = useQueryClient();
  const refresh = useWorkRefresh();
  return useMutation({
    mutationFn: ({ project, ref, patch }: WorkSave) => patchWork(project, ref, patch),
    onSuccess: (view, { project, ref }) => {
      if (view.work_item) putItem(qc, view.work_item);
      qc.setQueryData([...WORK, project, "one", ref], view);
    },
    onSettled: (_view, _error, { project }) => void refresh(project),
  });
}

/** The same change for several items of a project. */
export const changeWorkOf = (project: string, ids: Iterable<string>, patch: WorkPatch) => bulk(`${projectPath(project)}/work/bulk`, "change", ids, patch);

export function useNewItem(project: string) {
  const refresh = useWorkRefresh();
  return useMutation({
    mutationFn: (input: NewItem) => apiFetch<WorkItem & { undo?: UndoTicket }>(`${projectPath(project)}/work`, post(input)),
    onSuccess: () => refresh(project),
  });
}

export function useNewEpic(project: string) {
  const refresh = useWorkRefresh();
  return useMutation({
    mutationFn: (input: NewEpic) => apiFetch<Epic & { undo?: UndoTicket }>(`${projectPath(project)}/epics`, post(input)),
    onSuccess: () => refresh(project),
  });
}

/** Puts work items away, or back on the board. */
export function useArchiveItems(project: string, to: "archive" | "restore") {
  const refresh = useWorkRefresh();
  return useMutation({
    mutationFn: (refs: string[]) => apiFetch<ArchiveResult>(`${projectPath(project)}/work-${to}`, post({ refs })),
    onSuccess: () => refresh(project),
  });
}

const beforePath = (project: string) => `${projectPath(project)}/work-archive/closed-before`;

/** How many work items were closed before a day and are still on the board. */
export const useClosedBefore = (project: string, date: string) =>
  useQuery({ queryKey: [...WORK, project, "closed-before", date], queryFn: () => apiFetch<Clearing>(`${beforePath(project)}?${new URLSearchParams({ date })}`), enabled: date !== "", gcTime: 0 });

/** Archives them, when they are still as many as the reader was shown. */
export function useArchiveClosed(project: string) {
  const refresh = useWorkRefresh();
  return useMutation({
    mutationFn: (sent: { date: string; count: number }) => apiFetch<Clearing>(beforePath(project), post(sent)),
    onSettled: () => void refresh(project),
  });
}

/** What the Inbox says beside My work: how much of the reader's own work is late or due today. */
export function useMyWorkCount(enabled = true) {
  return useQuery({
    queryKey: [...WORK, "mine", "count"],
    queryFn: () => apiFetch<MyWorkCount>("/my-work/count"),
    enabled,
    refetchInterval: POLL_SECONDS * 1000,
    refetchIntervalInBackground: false,
  });
}
