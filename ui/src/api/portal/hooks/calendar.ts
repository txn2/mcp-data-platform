import { keepPreviousData, useQuery } from "@tanstack/react-query";

import { apiFetch } from "../client";
import { WORK } from "./work";

/** What has a day (#3657). A due date is a day; a run is a moment, on the day it has in the reader's time zone. */
export type CalendarKind = "work" | "team" | "epic" | "run";

export interface CalendarItem {
  kind: CalendarKind;
  /** The page of a work item or an epic, or the automation that runs. */
  id: string;
  name: string;
  reference?: string;
  project?: { id: string; name: string };
  person?: string;
  day: string;
  at?: string;
}

export interface CalendarDays {
  from: string;
  to: string;
  /** The kinds the reader can ask for. */
  kinds: CalendarKind[];
  items: CalendarItem[];
  /** The project asked for is gone, or not the reader's to open. */
  project_gone?: boolean;
}

export interface CalendarAsked {
  from: string;
  to: string;
  kinds: string[];
  project: string;
  /** With the reader's own late work from before the first day. */
  late: boolean;
}

const zone = () => Intl.DateTimeFormat().resolvedOptions().timeZone;

/** Its key is below that of all work, so a change of a due date is in it at once. */
export function useCalendar({ from, to, kinds, project, late }: CalendarAsked, { on = true, staleTime = 0 } = {}) {
  const asked = new URLSearchParams([["from", from], ["to", to], ["tz", zone()], ...kinds.map((k) => ["kind", k]), ...(project ? [["project", project]] : []), ...(late ? [["late", "true"]] : [])]).toString();
  return useQuery({
    queryKey: [...WORK, "calendar", asked],
    queryFn: () => apiFetch<CalendarDays>(`/calendar?${asked}`),
    enabled: on,
    staleTime,
    placeholderData: keepPreviousData,
  });
}
