import { useMemo } from "react";
import { useQuery, keepPreviousData } from "@tanstack/react-query";
import { ApiError, apiFetch, apiFetchRaw } from "../client";
import type {
  SystemInfo,
  ToolListResponse,
  ConnectionListResponse,
  AuditEvent,
  AuditEventResponse,
  AuditFiltersResponse,
  AuditSortColumn,
  SortOrder,
  TimeseriesBucket,
  BreakdownEntry,
  Overview,
  PerformanceStats,
  Resolution,
  BreakdownDimension,
} from "../types";
import { REFETCH_INTERVAL } from "./shared";

export function useSystemInfo(enabled = true) {
  return useQuery({
    queryKey: ["system", "info"],
    queryFn: () => apiFetch<SystemInfo>("/system/info"),
    refetchInterval: REFETCH_INTERVAL,
    enabled,
  });
}

export function useTools() {
  return useQuery({
    queryKey: ["tools"],
    queryFn: () => apiFetch<ToolListResponse>("/tools"),
  });
}

/** Returns a stable map of tool name → title from the tools list. */
export function useToolTitleMap(): Record<string, string> {
  const { data } = useTools();
  return useMemo(() => {
    const map: Record<string, string> = {};
    for (const t of data?.tools ?? []) {
      if (t.title) map[t.name] = t.title;
    }
    return map;
  }, [data]);
}

export function useConnections() {
  return useQuery({
    queryKey: ["connections"],
    queryFn: () => apiFetch<ConnectionListResponse>("/connections"),
    refetchInterval: REFETCH_INTERVAL,
  });
}

export interface AuditEventsParams {
  page?: number;
  perPage?: number;
  userId?: string;
  toolName?: string;
  toolkitKind?: string;
  connection?: string;
  source?: string;
  sessionId?: string;
  search?: string;
  sortBy?: AuditSortColumn;
  sortOrder?: SortOrder;
  success?: boolean | null;
  eventKind?: string;
  startTime?: string;
  endTime?: string;
}

// auditEventsQuery is the events route's query string, with the filters that
// are set.
function auditEventsQuery(params: AuditEventsParams): string {
  const query = new URLSearchParams();
  const filters: [string, string | number | undefined][] = [
    ["page", params.page],
    ["per_page", params.perPage],
    ["user_id", params.userId],
    ["tool_name", params.toolName],
    ["toolkit_kind", params.toolkitKind],
    ["connection", params.connection],
    ["source", params.source],
    ["session_id", params.sessionId],
    ["event_kind", params.eventKind],
    ["search", params.search],
    ["sort_by", params.sortBy],
    ["sort_order", params.sortOrder],
    ["start_time", params.startTime],
    ["end_time", params.endTime],
  ];
  for (const [name, value] of filters) {
    if (value) query.set(name, String(value));
  }
  if (params.success !== null && params.success !== undefined) query.set("success", String(params.success));
  return query.toString();
}

export function useAuditEvents(params: AuditEventsParams = {}) {
  const qs = auditEventsQuery(params);
  return useQuery({
    queryKey: ["audit", "events", params],
    queryFn: () =>
      apiFetch<AuditEventResponse>(`/audit/events${qs ? `?${qs}` : ""}`),
    refetchInterval: REFETCH_INTERVAL,
    placeholderData: keepPreviousData,
  });
}

/** What an export saved: how many events match, how many the file holds, and how far back it goes when it holds fewer. */
export interface AuditExport {
  file: Blob;
  name: string;
  saved: number;
  matching: number;
  matchingCapped: boolean;
  oldest: string | null;
}

/** Reads the file of every event the filters match, newest first, whatever page and order the table shows (#3557). */
export async function exportAuditEvents(params: AuditEventsParams, format: "csv" | "json"): Promise<AuditExport> {
  const qs = auditEventsQuery({ ...params, page: undefined, perPage: undefined, sortBy: undefined, sortOrder: undefined });
  const res = await apiFetchRaw(`/audit/events/export?format=${format}${qs ? `&${qs}` : ""}`);
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    throw new ApiError(res.status, body.detail || `The platform answered ${res.status}.`, body);
  }
  return {
    file: await res.blob(),
    name: `audit-events.${format}`,
    saved: Number(res.headers.get("X-Saved-Events")),
    matching: Number(res.headers.get("X-Matching-Events")),
    matchingCapped: res.headers.get("X-Matching-Events-Capped") === "true",
    oldest: res.headers.get("X-Oldest-Event"),
  };
}

/**
 * Reads one audit event by id. The session timeline carries only what a row
 * shows; opening its drawer needs the whole event, and the event list the
 * drawer is normally fed from is not loaded on that page.
 */
export function useAuditEvent(eventId: string | null) {
  return useQuery({
    queryKey: ["audit", "event", eventId],
    queryFn: () =>
      apiFetch<AuditEvent>(`/audit/events/${encodeURIComponent(eventId ?? "")}`),
    // The call on show stays while the next one is read.
    placeholderData: keepPreviousData,
    enabled: Boolean(eventId),
  });
}

// useAuditFilters reads the audit filter facets, an administrator's read.
// `enabled` lets a surface shown to others mount it without a refused call.
export function useAuditFilters(options?: { enabled?: boolean }) {
  return useQuery({
    queryKey: ["audit", "filters"],
    queryFn: () => apiFetch<AuditFiltersResponse>("/audit/events/filters"),
    staleTime: 60_000,
    enabled: options?.enabled ?? true,
  });
}

interface TimeseriesParams {
  resolution?: Resolution;
  eventKind?: string;
  startTime?: string;
  endTime?: string;
}

export function useAuditTimeseries(params: TimeseriesParams = {}) {
  const searchParams = new URLSearchParams();
  if (params.resolution)
    searchParams.set("resolution", params.resolution);
  if (params.eventKind) searchParams.set("event_kind", params.eventKind);
  if (params.startTime) searchParams.set("start_time", params.startTime);
  if (params.endTime) searchParams.set("end_time", params.endTime);

  const qs = searchParams.toString();
  return useQuery({
    queryKey: ["audit", "metrics", "timeseries", params],
    queryFn: () =>
      apiFetch<TimeseriesBucket[]>(
        `/audit/metrics/timeseries${qs ? `?${qs}` : ""}`,
      ),
    refetchInterval: REFETCH_INTERVAL,
  });
}

interface BreakdownParams {
  groupBy: BreakdownDimension;
  limit?: number;
  /** Only the calls that succeeded (true) or failed (false) (#2795). */
  success?: boolean;
  eventKind?: string;
  startTime?: string;
  endTime?: string;
}

export function useAuditBreakdown(params: BreakdownParams) {
  const searchParams = new URLSearchParams();
  searchParams.set("group_by", params.groupBy);
  if (params.limit) searchParams.set("limit", String(params.limit));
  if (params.success !== undefined) searchParams.set("success", String(params.success));
  if (params.eventKind) searchParams.set("event_kind", params.eventKind);
  if (params.startTime) searchParams.set("start_time", params.startTime);
  if (params.endTime) searchParams.set("end_time", params.endTime);

  return useQuery({
    queryKey: ["audit", "metrics", "breakdown", params],
    queryFn: () =>
      apiFetch<BreakdownEntry[]>(
        `/audit/metrics/breakdown?${searchParams.toString()}`,
      ),
    refetchInterval: REFETCH_INTERVAL,
  });
}

interface TimeRangeParams {
  eventKind?: string;
  startTime?: string;
  endTime?: string;
}

export function useAuditOverview(params: TimeRangeParams = {}) {
  const searchParams = new URLSearchParams();
  if (params.eventKind) searchParams.set("event_kind", params.eventKind);
  if (params.startTime) searchParams.set("start_time", params.startTime);
  if (params.endTime) searchParams.set("end_time", params.endTime);

  const qs = searchParams.toString();
  return useQuery({
    queryKey: ["audit", "metrics", "overview", params],
    queryFn: () =>
      apiFetch<Overview>(`/audit/metrics/overview${qs ? `?${qs}` : ""}`),
    refetchInterval: REFETCH_INTERVAL,
  });
}

export function useAuditPerformance(params: TimeRangeParams = {}) {
  const searchParams = new URLSearchParams();
  if (params.eventKind) searchParams.set("event_kind", params.eventKind);
  if (params.startTime) searchParams.set("start_time", params.startTime);
  if (params.endTime) searchParams.set("end_time", params.endTime);

  const qs = searchParams.toString();
  return useQuery({
    queryKey: ["audit", "metrics", "performance", params],
    queryFn: () =>
      apiFetch<PerformanceStats>(
        `/audit/metrics/performance${qs ? `?${qs}` : ""}`,
      ),
    refetchInterval: REFETCH_INTERVAL,
  });
}
