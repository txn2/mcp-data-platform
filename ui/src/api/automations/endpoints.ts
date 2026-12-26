import { useQuery } from "@tanstack/react-query";

import { useServerList, type ServerList } from "@/api/list";
import { homeZone } from "@/lib/fieldTime";
import type { ListState } from "@/lib/list";
import { apiFetch as adminFetch } from "../admin/client";
import { apiFetch } from "../portal/client";
import { ENDPOINTS, pathOf, post } from "./keys";
import type { NamedAutomation } from "./types";

// The addresses where automations answer, for administrators (#3403, #3404).

export type Access = "authenticated" | "public" | "bot_check" | "application";
export type Lately = "24h" | "7d";

export interface Traffic {
  requests: number;
  /** The automation broke. */
  failed: number;
  /** It answered that the request was wrong. */
  mistakes: number;
  /** Turned away before the automation started. */
  refused: number;
  half_ms?: number;
  most_ms?: number;
  last_at?: string;
}

export interface Endpoint extends Traffic {
  id: string;
  name: string;
  url: string;
  form: boolean;
  automation: NamedAutomation & { owner: string };
  enabled: boolean;
  access: Access;
  bot_check?: string;
  /** `persona:<name>` and `api_key:<name>`. */
  callers: string[];
  methods: string[];
}

export const useEndpoints = (state: ListState, at: Lately, enabled = true) =>
  useServerList<Endpoint>({ queryKey: [...ENDPOINTS, at], path: `/script-endpoints/list?at=${at}`, state, people: ["owner"], admin: true, enabled });

export interface Candidate extends NamedAutomation {
  can_answer: boolean;
  reason?: string;
  form: boolean;
  endpoints: number;
}

/** The automations a new endpoint could belong to: those that can answer first. */
export const findCandidates = (q: string, signal?: AbortSignal) => adminFetch<ServerList<Candidate>>(`/script-endpoints/automations?${new URLSearchParams({ q, per_page: "50" })}`, { signal });

export interface Principal {
  principal: string;
  principal_kind: "persona" | "api_key" | "email";
  display_name?: string;
  people?: number;
  note?: string;
  last_used_at?: string;
}

/** The personas and the keys that can be let in. */
export const findPrincipals = (automation: string, q: string, signal?: AbortSignal) =>
  apiFetch<ServerList<Principal>>(pathOf(automation, `/principals?${new URLSearchParams([["f.kind", "persona"], ["f.kind", "api_key"], ["per_page", "100"], ["q", q]])}`), { signal });

export interface EndpointSettings {
  name: string;
  methods: string[];
  auth_mode: string;
  bot_check?: string;
  callers: string[];
  allowed_origins: string[];
  rate_limit: number;
  caller_rate_limit: number;
  ip_rate_limit: number;
  max_body_bytes: number;
  max_memory_bytes: number;
  timeout_seconds: number;
  response_mode: string;
  path?: string;
}

export const createEndpoint = (automation: string, settings: Partial<EndpointSettings>) => post<{ id?: string }>(pathOf(automation, "/handlers"), { kind: "endpoint", ...settings });

export interface FailedWith {
  message: string;
  line?: number;
  /** All that was said, for the person who writes the code. */
  text?: string;
  count: number;
  first_at: string;
  last_at: string;
  version?: number;
  methods?: string[];
  status?: number;
  times?: string[];
}

export type RefusalReason = "bot_check" | "rate_limit" | "caller_rate_limit" | "ip_rate_limit" | "body_limit" | "credential" | "caller" | "origin";

export interface EndpointNumbers {
  from: string;
  to: string;
  step: "hour" | "day";
  endpoint: Endpoint;
  settings: EndpointSettings;
  version?: number;
  saved_at?: string;
  now: Traffic;
  before: Traffic;
  steps: { start: string; answered: number; mistakes: number; failed: number; refused: number }[];
  refusals: { reason: RefusalReason; count: number; limit?: number }[];
  callers: { caller: string; requests: number }[];
  failures: FailedWith[];
  failure_kinds: number;
}

export const useEndpointNumbers = (name: string, at: Lately) =>
  useQuery({
    queryKey: [...ENDPOINTS, "one", name, at],
    queryFn: () => adminFetch<EndpointNumbers>(`/script-endpoints/${encodeURIComponent(name)}/numbers?${new URLSearchParams({ at, tz: homeZone() })}`),
    placeholderData: (was) => was,
    refetchInterval: 60_000,
  });

export interface OneFailure {
  id: string;
  created_at: string;
  method: string;
  status: number;
  error: string;
  version?: number;
  duration_ms?: number;
}

/** The newest 50 failed requests, one by one. */
export const useEndpointFailures = (name: string, enabled: boolean) =>
  useQuery({ queryKey: [...ENDPOINTS, "one", name, "failures"], queryFn: () => adminFetch<{ failures?: OneFailure[] }>(`/endpoints/${encodeURIComponent(name)}`), enabled });
