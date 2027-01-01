import { keepPreviousData, useInfiniteQuery, useQuery } from "@tanstack/react-query";

import { apiFetch } from "../client";
import type { ProjectDate } from "./projectDates";
import { PROJECTS, projectPath } from "./projectHeader";
import type { WorkState } from "./work";

// What happened to a project and its work (#3322): counted by kind and time,
// and line by line. The server leaves out what the reader cannot open.

export interface TimelineSum {
  changes: number;
  runs: number;
  failed: number;
  rolled_back: number;
}

export interface TimelineTable {
  from: string;
  to: string;
  step: string;
  /** Where each column starts, with the end of the last one. */
  cuts: string[];
  rows: { kind: string; cells: (TimelineSum & { column: number })[] }[];
  sum: TimelineSum;
  /** A search read only the newest so many changes. */
  searched?: number;
}

/** A piece of a sentence. A thing has a name, and a path where the reader can open it. */
export interface TimelinePart {
  text?: string;
  name?: string;
  path?: string;
  /** What of it: "release 14". */
  detail?: string;
  person?: string;
  day?: string;
}

/** What an automation ran on one day. */
export interface RunDay {
  automation: string;
  name: string;
  path?: string;
  day: string;
  runs: number;
  failed: number;
  first_at?: string;
  failed_from?: string;
  failed_to?: string;
}

export interface TimelineLine {
  id: string;
  at: string;
  kind: string;
  what: string;
  actor?: string;
  /** An assistant did it for the actor. */
  agent?: boolean;
  /** What is said is the whole sentence, as a notification has it. */
  whole?: boolean;
  said?: TimelinePart[];
  note?: string;
  wrong?: boolean;
  /** It happened before the thing was added to the project. */
  before_link?: boolean;
  project: string;
  project_name: string;
  runs?: RunDay;
  /** The automation that did it, in place of a person. */
  automation?: { name: string; path?: string };
  /** The pictures that came with a comment. */
  pictures?: { resource_id: string; name: string }[];
  /** The versions of one thing saved on one day, the newest first (#3735). */
  versions?: { at: string; name: string; path?: string }[];
  /** How many there are, when more than are listed. */
  version_count?: number;
}

export interface TimelineLines {
  lines: TimelineLine[];
  next_cursor?: string;
  total: number;
  sum: TimelineSum;
  /** Runs on days that went well, which are counted and not listed. */
  quiet_runs: number;
  from: string;
  to: string;
  runs_kept_days?: number;
  searched?: number;
}

export interface TimelineChoice {
  value: string;
  label?: string;
  count: number;
}

export interface TimelineOffered {
  kinds: TimelineChoice[];
  what: TimelineChoice[];
  people: TimelineChoice[];
  /** How many went wrong in this time. */
  wrong: number;
  /** The newest change before this time. */
  before_at?: string;
  first_at?: string;
  /** How many changes there are in all time. */
  all: number;
  /** The last day that something is planned for, where that is after today (#3594). */
  planned_to?: string;
}

/** An epic or a work item with a start date, a due date or both (#3594). */
export interface PlannedLine {
  id: string;
  kind: "epic" | "work_item";
  reference: string;
  title: string;
  path: string;
  start?: string;
  due?: string;
  /** Of a work item. */
  state?: WorkState;
  assignee?: string;
  /** The epic of a work item. */
  epic?: string;
  /** Of an epic: how many of its work items are closed. */
  counts?: { closed: number; total: number };
  /** An epic without an end. */
  ongoing?: boolean;
  /** The epic is closed. */
  closed?: boolean;
  late: boolean;
  project: string;
  project_name: string;
}

export interface TimelinePlanned {
  lines: PlannedLine[];
  dates: ProjectDate[];
  /** Open work items with no date at all, of the project and of those below it when they are included. */
  undated: number;
  /** The projects they are in. */
  undated_in?: string[];
}

export interface TimelineRun {
  id: string;
  at: string;
  status: string;
  started?: string;
  by?: string;
  why?: string;
  path?: string;
}

export interface TimelineAsked {
  from?: string;
  to?: string;
  kinds: string[];
  what: string[];
  who: string[];
  wrong: boolean;
  q: string;
  sub: boolean;
}

/** In place of a project: what the reader was told, and their own work and dates in every project (#3598). */
export const MINE = "me";

/** The changes made by no person. */
export const AUTOMATIONS = "-";
export const LINES_AT_MOST = 2000;

const zone = () => Intl.DateTimeFormat().resolvedOptions().timeZone;

function query(asked: Partial<TimelineAsked>, more: Record<string, string | number | boolean | undefined> = {}): string {
  const q = new URLSearchParams({ tz: zone() });
  for (const [key, value] of Object.entries({ from: asked.from, to: asked.to, q: asked.q, wrong: asked.wrong, include_sub_projects: asked.sub, ...more })) if (value) q.set(key, String(value));
  for (const [key, values] of [["kind", asked.kinds], ["what", asked.what], ["who", asked.who]] as const) for (const v of values ?? []) q.append(key, v);
  return q.toString();
}

/** Read again whenever it is opened: what it shows changes on every other page (#3735). */
const NOW = { staleTime: 0 };

const keyOf = (id: string, part: string, ...rest: unknown[]) => [...PROJECTS, id, "timeline", part, ...rest];
const at = (id: string, part: string) => (id === MINE ? `/my-timeline/${part}` : `${projectPath(id)}/timeline/${part}`);

export const useTimelineTable = (id: string, asked: TimelineAsked, columns: number, enabled: boolean) =>
  useQuery({ queryKey: keyOf(id, "table", asked, columns), queryFn: () => apiFetch<TimelineTable>(`${at(id, "table")}?${query(asked, { columns })}`), placeholderData: keepPreviousData, enabled: enabled && columns > 0, ...NOW });

export const readLines = (id: string, asked: TimelineAsked, more: { limit?: number; cursor?: string; all_runs?: boolean }) => apiFetch<TimelineLines>(`${at(id, "lines")}?${query(asked, more)}`);

export const useTimelineLines = (id: string, asked: TimelineAsked, allRuns: boolean) =>
  useInfiniteQuery({
    queryKey: keyOf(id, "lines", asked, allRuns),
    queryFn: ({ pageParam }) => readLines(id, asked, { cursor: pageParam, all_runs: allRuns }),
    initialPageParam: "",
    getNextPageParam: (last) => last.next_cursor || undefined,
    placeholderData: keepPreviousData,
    ...NOW,
  });

/** What is planned in a time, before and after today. */
export const useTimelinePlanned = (id: string, asked: TimelineAsked) =>
  useQuery({ queryKey: keyOf(id, "planned", asked), queryFn: () => apiFetch<TimelinePlanned>(`${at(id, "planned")}?${query(asked)}`), placeholderData: keepPreviousData, ...NOW });

/** What there is to choose from in a time, whatever is chosen now. */
export const useTimelineOffered = (id: string, { from, to, sub }: Pick<TimelineAsked, "from" | "to" | "sub">) =>
  useQuery({ queryKey: keyOf(id, "offered", from, to, sub), queryFn: () => apiFetch<TimelineOffered>(`${at(id, "offered")}?${query({ from, to, sub })}`), placeholderData: keepPreviousData, ...NOW });

/** How much a choice of filters leaves. */
export const useTimelineCount = (id: string, asked: TimelineAsked, enabled: boolean) =>
  useQuery({ queryKey: keyOf(id, "count", asked), queryFn: () => readLines(id, asked, { limit: 1 }).then((r) => r.sum), placeholderData: keepPreviousData, enabled, ...NOW });

/** The runs of one automation on one day, those that failed first. */
export const useTimelineRuns = (id: string, { automation, day }: RunDay, sub: boolean) =>
  useQuery({ queryKey: keyOf(id, "runs", automation, day, sub), queryFn: () => apiFetch<{ runs: TimelineRun[]; total: number }>(`${at(id, "runs")}?${query({ from: day, to: day, sub }, { automation, failed_first: true })}`), ...NOW });
