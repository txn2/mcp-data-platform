import { useQuery } from "@tanstack/react-query";

import { listQuery, useListItem, useServerList, type ListPlace } from "@/api/list";
import type { ListState } from "@/lib/list";
import type { OpenRow } from "@/lib/useListAddress";
import { ApiError, apiFetch, apiFetchRaw } from "../client";
import type { AuditEvent } from "../types";

// The record of everything the platform was asked and did (#3439).

export type EventResult = "worked" | "failed" | "waited";

export interface EventRow {
  id: string;
  at: string;
  tool: string;
  title: string;
  /** The tool is no longer on the platform. */
  gone: boolean;
  result: EventResult;
  /** An address, or the name of a key or a script. */
  person: string;
  api_key?: string;
  persona?: string;
  purpose?: string;
  reason?: string;
  reason_name?: string;
  /** The start of what a failed call answered. Its page has all of it. */
  error?: string;
  connection?: string;
  took_ms: number;
  source: string;
  source_name: string;
  kind: string;
  kind_name: string;
  /** Descriptions from the catalog were added to the answer. */
  background: boolean;
  session?: string;
}

export interface EventPage extends EventRow {
  event: AuditEvent & { event_kind?: string };
  session_facts?: { id: string; calls: number; started_at: string };
  /** The request that was filed for a call that waited. */
  approval_id?: string;
  place: ListPlace;
}

export interface EventsAnswer {
  /** The count stopped at `total`: there are more. */
  capped?: boolean;
  /** How many days an event is kept, 0 for always. */
  kept_days: number;
}

const EVENTS = ["audit", "list"] as const;
const PATH = "/audit/events/list";

export const useEvents = (state: ListState, options: { perPage?: number; grows?: boolean } = {}) =>
  useServerList<EventRow, EventsAnswer>({ queryKey: EVENTS, path: PATH, state, admin: true, people: ["by"], grows: true, ...options });

interface PageOptions {
  state: ListState;
  open: OpenRow;
  list: { rows: EventRow[]; total: number; perPage?: number; load?: string };
}

/** One event, whole. Its address ends in "/page", so it is read here and not by useListItem's own path. */
export const useEvent = ({ state, open, list }: PageOptions) =>
  useListItem<EventPage, EventRow>({ queryKey: EVENTS, path: "/audit/events", under: "/page", admin: true, state, open, list });

/** One recorded call by its id, for trying it again. */
export const useRecordedCall = (id: string | null) =>
  useQuery({ queryKey: [...EVENTS, "call", id], queryFn: () => apiFetch<EventPage>(`/audit/events/${encodeURIComponent(id!)}/page`), enabled: id !== null, staleTime: Infinity, retry: false });

/** What an export saved: how many events match, how many the file holds, and how far back it goes when it holds fewer. */
export interface EventsFile {
  file: Blob;
  name: string;
  saved: number;
  matching: number;
  matchingCapped: boolean;
  oldest: string | null;
}

/** Reads the file of every event the filters match, newest first, whatever page and order the list shows (#3557). */
export async function exportEvents(state: ListState, format: "csv" | "json"): Promise<EventsFile> {
  const q = listQuery({ ...state, page: 1, sort: null });
  const res = await apiFetchRaw(`${PATH}/export?format=${format}${q ? `&${q}` : ""}`);
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    throw new ApiError(res.status, body.detail || `The platform answered ${res.status}.`, body);
  }
  return {
    file: await res.blob(),
    name: `events-${new Date().toISOString().slice(0, 10)}.${format}`,
    saved: Number(res.headers.get("X-Saved-Events")),
    matching: Number(res.headers.get("X-Matching-Events")),
    matchingCapped: res.headers.get("X-Matching-Events-Capped") === "true",
    oldest: res.headers.get("X-Oldest-Event"),
  };
}
