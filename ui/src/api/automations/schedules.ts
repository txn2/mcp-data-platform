import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import { useDebounced } from "@/lib/useDebounced";
import { apiFetch } from "../portal/client";
import { again, AUTOMATIONS, post, remove, SCHEDULES } from "./keys";
import type { Schedule } from "./types";

// Every schedule, in a list and over time (#3400), and changing one.

export type Span = "day" | "week" | "quarter";
export type MarkKind = "done" | "failed" | "skipped" | "other" | "running" | "planned" | "paused";

export interface Mark {
  at: string;
  what: MarkKind;
  run_id?: string;
}

export interface TimelineRow {
  schedule: Schedule;
  /** It runs so often that its row is drawn as a band. */
  band?: boolean;
  counts: Partial<Record<MarkKind, number>>;
  marks: Mark[];
}

/** What the timeline says beside its rows. */
export interface TimelineMore {
  now: string;
  /** How many automations start in each part of the drawing. */
  starts: number[];
  busy?: { at: string; schedules: string[]; automations: number };
  clocks: { day: string; forward: boolean }[];
  project_gone?: boolean;
}

export const useSchedules = (state: ListState, enabled = true) => useServerList<Schedule, { project_gone?: boolean }>({ queryKey: SCHEDULES, path: "/schedules/list", state, people: ["owner"], enabled });

/** The runs of every schedule in one span of time, past and planned. */
export function useTimeline(state: ListState, { by, from, zone }: { by: Span; from: string; zone: string }, enabled: boolean) {
  return useServerList<TimelineRow & { id: string }, TimelineMore>({
    queryKey: SCHEDULES,
    path: `/schedules/timeline?${new URLSearchParams({ by, from, tz: zone })}`,
    rows: { in: "rows", id: (row) => (row as TimelineRow).schedule.id },
    state: { ...state, sort: null, page: 1 },
    people: ["owner"],
    refetchInterval: 60_000,
    enabled,
  });
}

export interface Preview {
  /** The next five runs. */
  runs?: string[];
  /** Why it cannot be used. */
  refusal?: string;
  /** Other automations that start at the same minute. */
  also?: string[];
  also_total?: number;
}

/** What a schedule comes to, before it is saved. `except` is the one that is changed. */
export function usePreview({ cron, timezone, ends_on, except }: { cron: string; timezone: string; ends_on?: string; except?: string }) {
  const asked = useDebounced(new URLSearchParams({ cron, timezone, ...(ends_on && { ends_on }), ...(except && { except }) }).toString(), 300);
  return useQuery({ queryKey: [...SCHEDULES, "preview", asked], queryFn: () => apiFetch<Preview>(`/schedules/preview?${asked}`), enabled: cron !== "", placeholderData: (was) => was });
}

export const removeSchedule = (id: string) => remove(`/handlers/${encodeURIComponent(id)}`);
export const switchHandler = (id: string, on: boolean) => post<object>(`/handlers/${encodeURIComponent(id)}/${on ? "enable" : "disable"}`);

/** Something done with a handler, after which everything about automations is read again. */
export function useHandlerWork<T>() {
  const qc = useQueryClient();
  return useMutation({ mutationFn: (work: () => Promise<T>) => work(), onSettled: () => again(qc, AUTOMATIONS) });
}
