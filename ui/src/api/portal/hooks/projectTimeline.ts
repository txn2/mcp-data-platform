import { keepPreviousData, useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { apiFetch } from "../client";

// A project's timeline (#3159): its own changes, and the releases, versions and
// runs of the linked work the reader may open. The server decides what each
// reader is shown, per entry, so nothing here is filtered for access.

export type TimelineKind = "project" | "site" | "application" | "automation" | "asset" | "knowledge_page" | "resource" | "prompt";

export interface TimelineRunDay {
  automation: string;
  day: string;
  from: string;
  to: string;
  runs: number;
  failed: number;
  succeeded: number;
}

export interface TimelineEntry {
  id: string;
  at: string;
  kind: TimelineKind;
  action: string;
  actor?: string;
  agent: boolean;
  who?: string;
  summary: string;
  /** The part of summary that is the item's name. */
  name?: string;
  /** What was written with the change: text, never markup. */
  note?: string;
  path?: string;
  link?: string;
  project: string;
  project_name: string;
  before_link?: boolean;
  runs?: TimelineRunDay;
}

export interface TimelinePage {
  entries: TimelineEntry[];
  next_cursor?: string;
  runs_kept_days: number;
}

/** Changes of one kind that stand at one place in the drawing. */
export interface TimelineMark {
  from: string;
  to: string;
  count: number;
  rolled_back: number;
}

export interface TimelineDay {
  from: string;
  to: string;
  runs: number;
  failed: number;
}

export interface TimelineMarks {
  from: string;
  to: string;
  created_at: string;
  created_by?: string;
  lanes: { kind: TimelineKind; marks: TimelineMark[] }[];
  days: TimelineDay[];
  failures: string[];
  runs_kept_days: number;
}

export interface TimelineRun {
  id: string;
  at: string;
  status: string;
  path: string;
}

export interface TimelineChoices {
  kinds: TimelineKind[];
  actions: string[];
  people: string[];
}

/** What a reader asks a timeline for; "" and [] ask for everything. */
export interface TimelineQuery {
  from?: string;
  to?: string;
  kinds?: TimelineKind[];
  actions?: string[];
  person?: string;
  sub?: boolean;
  limit?: number;
}

/** zone is the reader's time zone, which days are cut in. */
const zone = () => Intl.DateTimeFormat().resolvedOptions().timeZone;

function address(id: string, part: string, q: TimelineQuery, more: Record<string, string> = {}): string {
  const qs = new URLSearchParams({ tz: zone(), ...more });
  const add = (key: string, value: string | undefined) => value && qs.set(key, value);
  add("from", q.from);
  add("to", q.to);
  add("kinds", q.kinds?.join(","));
  add("actions", q.actions?.join(","));
  add("actor", q.person);
  if (q.sub) qs.set("include_sub_projects", "true");
  if (q.limit) qs.set("limit", String(q.limit));
  return `/projects/${encodeURIComponent(id)}/timeline${part}?${qs}`;
}

const key = (id: string) => ["projects", id, "timeline"]; // under the project, so a change to it reads its timeline again

/** fetchTimeline is one page of entries, newest first. */
export const fetchTimeline = (id: string, q: TimelineQuery, cursor?: string) => apiFetch<TimelinePage>(address(id, "", q, cursor ? { cursor } : {}));

/** useTimeline is the entries, a page at a time. */
export function useTimeline(id: string, q: TimelineQuery) {
  return useInfiniteQuery({
    queryKey: [...key(id), "entries", q],
    queryFn: ({ pageParam }) => fetchTimeline(id, q, pageParam),
    initialPageParam: "",
    getNextPageParam: (last) => last.next_cursor || undefined,
  });
}

/** useTimelineMarks is what the drawing shows of a range; the last drawing stays up while the next is read. */
export function useTimelineMarks(id: string, q: TimelineQuery, enabled = true) {
  return useQuery({
    queryKey: [...key(id), "marks", q],
    queryFn: () => apiFetch<TimelineMarks>(address(id, "/marks", q)),
    placeholderData: keepPreviousData,
    enabled,
  });
}

/** useTimelineRuns is the runs one automation's day stands for. */
export function useTimelineRuns(id: string, day: TimelineRunDay, sub: boolean) {
  return useQuery({
    queryKey: [...key(id), "runs", day.automation, day.from, day.to, sub],
    queryFn: () => apiFetch<{ runs: TimelineRun[]; total: number }>(address(id, "/runs", { from: day.from, to: day.to, sub }, { automation: day.automation })),
  });
}

/** useTimelineChoices is the kinds, actions and people of the entries the reader sees. */
export function useTimelineChoices(id: string, sub: boolean) {
  return useQuery({
    queryKey: [...key(id), "filters", sub],
    queryFn: () => apiFetch<TimelineChoices>(address(id, "/filters", { sub })),
    placeholderData: keepPreviousData,
  });
}
