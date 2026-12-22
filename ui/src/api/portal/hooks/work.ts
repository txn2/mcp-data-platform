import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "../client";

// A project's epics and work items (#3259, #3260) and the reader's own work
// across projects (#3261). The server decides what each reader is shown: every
// list, count and total holds only projects the reader opens at that moment,
// and a project or reference they cannot open answers 404 like one that does
// not exist. Nothing here filters for access.

export type WorkState = "backlog" | "todo" | "doing" | "blocked" | "closed";
export type WorkOutcome = "done" | "dropped";
export type EpicStatus = "open" | "closed" | "active" | "archived";

/** The states of a work item, in the board's order. */
export const WORK_STATES: WorkState[] = ["backlog", "todo", "doing", "blocked", "closed"];

export interface WorkRef {
  id: string;
  reference: string;
  title: string;
  due?: string;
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
  doing: number;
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
  created_by: string;
  created_at: string;
  updated_at: string;
  portal_url?: string;
  history?: WorkChange[];
}

export interface Board {
  project: string;
  key: string;
  can_write: boolean;
  epics: Epic[];
  items: WorkItem[];
  poll_seconds: number;
  /** closed_hidden is how many older closed items the filters would show, left out unless closed=all. */
  closed_hidden: number;
  /** hidden is how many of the board's items the filters leave out. */
  hidden: number;
}

/** WorkView is one epic or one work item: exactly one of the two is set. */
export interface WorkView {
  epic?: Epic;
  work_item?: WorkItem;
}

export interface WorkGroup {
  key: string;
  label: string;
  items: WorkItem[];
}

/** MyWorkCount is the reader's open work: due counts what is late or due today. */
export interface MyWorkCount {
  open: number;
  late: number;
  due: number;
}

export interface MyWork {
  count: number;
  late: number;
  due: number;
  groups: WorkGroup[];
}

/** BoardFilter narrows a board: each field left out means any. */
export interface BoardFilter {
  epic?: string;
  state?: WorkState[];
  /** An address, "me" for the reader's own, "none" for unassigned. */
  assignee?: string;
  late?: boolean;
  q?: string;
  /** closed "all" holds every closed item, not only those closed in the last 14 days. */
  closed?: "all";
}

export interface ItemInput {
  epic?: string;
  title: string;
  text?: string;
  state?: WorkState;
  assignee?: string;
  due?: string;
  blocked_reason?: string;
  blocked_by?: string;
  outcome?: WorkOutcome;
}

/** EpicInput is a new epic: dated, open until it is closed, or ongoing, with no due date. */
export interface EpicInput {
  title: string;
  text?: string;
  ongoing?: boolean;
  owner?: string;
  due?: string;
}

/** WorkPatch is a change: a field left out is kept, an empty string clears it. */
export interface WorkPatch {
  title?: string;
  text?: string;
  base_version?: number;
  state?: WorkState;
  blocked_reason?: string;
  blocked_by?: string;
  outcome?: WorkOutcome;
  assignee?: string;
  epic?: string;
  /** rank places a work item in its column; before and after place it beside another, by reference (one of the two). */
  rank?: number;
  before?: string;
  after?: string;
  status?: EpicStatus;
  owner?: string;
  sub_project?: string;
  due?: string;
}

/** POLL_SECONDS is how often a board reads again when the server does not say. */
export const POLL_SECONDS = 15;

const json = (body: unknown): RequestInit => ({
  body: JSON.stringify(body),
  headers: { "Content-Type": "application/json" },
});

const projectPath = (project: string) => `/projects/${encodeURIComponent(project)}`;

/** boardQuery is a filter as the board route reads it. */
export function boardQuery(f: BoardFilter): string {
  const p = new URLSearchParams();
  if (f.epic) p.set("epic", f.epic);
  for (const s of f.state ?? []) p.append("state", s);
  if (f.assignee) p.set("assignee", f.assignee);
  if (f.late) p.set("late", "true");
  if (f.q) p.set("q", f.q);
  if (f.closed) p.set("closed", f.closed);
  const s = p.toString();
  return s ? `?${s}` : "";
}

export const workKeys = {
  all: ["work"] as const,
  board: (project: string, f: BoardFilter) => ["work", "board", project, boardQuery(f)] as const,
  one: (project: string, ref: string) => ["work", "one", project, ref] as const,
  epics: (project: string) => ["work", "epics", project] as const,
  mine: ["work", "mine"] as const,
  count: ["work", "mine", "count"] as const,
};

/**
 * useBoard is a project's board. It reads again every poll_seconds while the
 * page is in view (decision 6: the portal has no live channel); a hidden tab
 * does not poll.
 */
export function useBoard(project: string, filter: BoardFilter = {}) {
  return useQuery({
    queryKey: workKeys.board(project, filter),
    queryFn: () => apiFetch<Board>(`${projectPath(project)}/work${boardQuery(filter)}`),
    enabled: project !== "",
    placeholderData: keepPreviousData,
    refetchInterval: (q) => (q.state.data?.poll_seconds || POLL_SECONDS) * 1000,
    refetchIntervalInBackground: false,
    retry: (n, e) => n < 2 && (e as { status?: number }).status !== 404,
  });
}

/** useWork is one epic or work item of a project, by reference or id. */
export function useWork(project: string, ref: string) {
  return useQuery({
    queryKey: workKeys.one(project, ref),
    queryFn: () => apiFetch<WorkView>(`${projectPath(project)}/work/${encodeURIComponent(ref)}`),
    enabled: project !== "" && ref !== "",
    retry: (n, e) => n < 2 && (e as { status?: number }).status !== 404,
  });
}

/** useEpics is a project's epics, the open ones only when asked. */
export function useEpics(project: string, open = false) {
  return useQuery({
    queryKey: [...workKeys.epics(project), open],
    queryFn: () => apiFetch<{ epics: Epic[] }>(`${projectPath(project)}/epics${open ? "?open=true" : ""}`).then((r) => r.epics ?? []),
    enabled: project !== "",
  });
}

/** useChangeWork changes an epic or a work item of the project it is in. */
export function useChangeWork() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ project, ref, patch }: { project: string; ref: string; patch: WorkPatch }) =>
      apiFetch<WorkView>(`${projectPath(project)}/work/${encodeURIComponent(ref)}`, { method: "PATCH", ...json(patch) }),
    onSettled: () => qc.invalidateQueries({ queryKey: workKeys.all }),
  });
}

/** useCreateItem adds a work item to a project, in Ongoing work unless an epic is named. */
export function useCreateItem(project: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (input: ItemInput) => apiFetch<WorkItem>(`${projectPath(project)}/work`, { method: "POST", ...json(input) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: workKeys.all }),
  });
}

/** useCreateEpic adds an epic to a project. */
export function useCreateEpic(project: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (input: EpicInput) => apiFetch<Epic>(`${projectPath(project)}/epics`, { method: "POST", ...json(input) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: workKeys.all }),
  });
}

/** useMyWork is the open work assigned to the reader in every project they open (#3261). */
export function useMyWork() {
  return useQuery({
    queryKey: workKeys.mine,
    queryFn: () => apiFetch<MyWork>("/my-work"),
    refetchInterval: POLL_SECONDS * 1000,
    refetchIntervalInBackground: false,
  });
}

/**
 * useMyWorkCount is the count the My work nav item shows (#3261): the open
 * work assigned to the reader that is late or due today. It reads again every
 * 15 seconds while the page is in view; a hidden tab does not poll.
 */
export function useMyWorkCount(enabled = true) {
  return useQuery({
    queryKey: workKeys.count,
    queryFn: () => apiFetch<MyWorkCount>("/my-work/count"),
    enabled,
    refetchInterval: POLL_SECONDS * 1000,
    refetchIntervalInBackground: false,
  });
}
