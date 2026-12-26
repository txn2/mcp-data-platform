import { useQuery } from "@tanstack/react-query";
import { apiFetch } from "../client";
import type {
  SystemInfo,
  ToolListResponse,
  ConnectionListResponse,
  AuditFiltersResponse,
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

export function useConnections() {
  return useQuery({
    queryKey: ["connections"],
    queryFn: () => apiFetch<ConnectionListResponse>("/connections"),
    refetchInterval: REFETCH_INTERVAL,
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
