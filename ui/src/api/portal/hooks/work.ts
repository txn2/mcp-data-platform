import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "../client";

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

export type ArchiveOutcome = WorkOutcome | "backlog";
export type ArchiveSort = "archived" | "closed" | "reference" | "title";

/** ArchiveFilter narrows and orders a project's archive: each field left out means any. Dates are YYYY-MM-DD, both ends in the range. */
export interface ArchiveFilter {
  q?: string;
  epic?: string;
  /** An address, "me" for the reader's own, "none" for unassigned. */
  assignee?: string;
  /** "backlog" is an item archived from Backlog, which has no outcome. */
  outcome?: ArchiveOutcome;
  closed_from?: string;
  closed_to?: string;
  archived_from?: string;
  archived_to?: string;
  /** archived when left out. */
  sort?: ArchiveSort;
  /** desc when left out. */
  order?: "asc" | "desc";
  offset?: number;
}

/** ArchivePage is one page of a project's archived work items. */
export interface ArchivePage {
  items: WorkItem[];
  total: number;
  limit: number;
  offset: number;
  can_archive: boolean;
}

/** ArchiveResult is what archiving or restoring several items came to: the ones changed, and the ones left as they were with why. */
export interface ArchiveResult {
  items: WorkItem[];
  refused: { ref: string; reason: string }[];
}

/** Clearing is the work items closed before a date: how many there are, or how many were archived. */
export interface Clearing {
  closed_before: string;
  count: number;
  archived: boolean;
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

/** archiveQuery is a filter as the archive route reads it. */
export function archiveQuery(f: ArchiveFilter): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(f)) if (v) p.set(k, String(v));
  const s = p.toString();
  return s ? `?${s}` : "";
}

export const workKeys = {
  all: ["work"] as const,
  board: (project: string, f: BoardFilter) => ["work", "board", project, boardQuery(f)] as const,
  one: (project: string, ref: string) => ["work", "one", project, ref] as const,
  archive: (project: string, f: ArchiveFilter) => ["work", "archive", project, archiveQuery(f)] as const,
  closedBefore: (project: string, date: string) => ["work", "closed-before", project, date] as const,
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

/** useArchive is one page of a project's archived work items. */
export function useArchive(project: string, filter: ArchiveFilter) {
  return useQuery({
    queryKey: workKeys.archive(project, filter),
    queryFn: () => apiFetch<ArchivePage>(`${projectPath(project)}/work-archive${archiveQuery(filter)}`),
    enabled: project !== "",
    placeholderData: keepPreviousData,
    retry: (n, e) => n < 2 && (e as { status?: number }).status !== 404,
  });
}

/** useArchiveItems archives work items of a project, or restores them, by reference or id. */
export function useArchiveItems(project: string, to: "archive" | "restore") {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (refs: string[]) => apiFetch<ArchiveResult>(`${projectPath(project)}/work-${to}`, { method: "POST", ...json({ refs }) }),
    // Not awaited: the caller hears the answer before the board is read again.
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: workKeys.all });
    },
  });
}

/** useClosedBefore is how many work items of a project were closed before a date and are not archived. */
export function useClosedBefore(project: string, date: string) {
  return useQuery({
    queryKey: workKeys.closedBefore(project, date),
    queryFn: () => apiFetch<Clearing>(`${projectPath(project)}/work-archive/closed-before?date=${encodeURIComponent(date)}`),
    enabled: project !== "" && date !== "",
    gcTime: 0,
  });
}

/** useArchiveClosedBefore archives the work items closed before a date, when they are still as many as the reader was shown. */
export function useArchiveClosedBefore(project: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ date, count }: { date: string; count: number }) => apiFetch<Clearing>(`${projectPath(project)}/work-archive/closed-before`, { method: "POST", ...json({ date, count }) }),
    // Not awaited: the caller hears the answer before the board is read again.
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: workKeys.all });
    },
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
