import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { useServerList, type ListPlace, type ServerList } from "@/api/list";
import { one, RUNS } from "@/api/automations/keys";
import type { ListState } from "@/lib/list";
import { ApiError, apiFetch } from "../client";
import { approvalsKey, type ApprovalRequest, type ApprovalStatus } from "./approvals";
import { refreshWaiting, type WaitsOn } from "./waiting";

// Approvals (#3331, #3332): what waits for a person's decision, what they
// asked for, and one request with what a yes and a no would do.

export type RequestType =
  | "call" | "plan" | "file" | "handler_version" | "form"
  | "site_release" | "site_public" | "site_redirect" | "site_folder" | "site_application"
  | "application_identity" | "application_release" | "rename";

export type RequestPart = "decide" | "asked" | "all";

export interface RequestRow {
  id: string;
  type: RequestType;
  /** What is asked, in one sentence. */
  asks: string;
  reason?: string;
  status: ApprovalStatus;
  requested_by: string;
  /** An assistant asked in the person's name. */
  by_agent?: boolean;
  created_at: string;
  expires_at?: string;
  /** When it was decided, taken back or ran out. */
  closed_at?: string;
  decided_by?: string;
  can_decide: boolean;
  can_withdraw: boolean;
  /** Who a request that waits is waiting on (#3600). */
  waits_on?: WaitsOn;
}

/** What stands around a request: what is in use now, and what it would become. */
export interface RequestFacts {
  now: { version?: number; since?: string; by?: string; value?: string; hosts?: string[] };
  to?: string;
  keeps_path?: boolean;
  folders?: { path: string; now: string; to: string }[];
  owner?: string;
  run?: { id: string; at: string; status: string };
  /** Whether what was allowed has been carried out. */
  done: boolean;
  done_at?: string;
}

/** What a yes and a no do, written by the server for the person who reads. */
export interface RequestWords {
  approve: string[];
  warning?: string;
  decline: string;
  /** Why it can only be declined. */
  blocked?: string;
  /** What became of it. */
  outcome?: string;
}

export interface RequestPage extends RequestRow {
  request: ApprovalRequest;
  facts: RequestFacts;
  words: RequestWords;
  /** Where it stands among what waits for the reader. Position 0: it does not. */
  queue: ListPlace;
  /** The reader may open the file itself. */
  can_open?: boolean;
}

export interface RequestTypeWords {
  type: RequestType;
  label: string;
  means: string;
}

export interface RequestList {
  /** How many each part of the list has, and how many the same search finds there. */
  parts: Record<RequestPart, { all: number; total: number }>;
  types: RequestTypeWords[];
}

export const useRequests = (part: RequestPart, state: ListState, enabled = true) =>
  useServerList<RequestRow, RequestList>({ queryKey: [...approvalsKey, "list"], path: `/approvals/list?part=${part}`, state, enabled, people: ["by", "decided_by"], grows: part === "decide" });

/** How many requests each part of the list has. */
export const useApprovalParts = (enabled: boolean) =>
  useQuery({
    queryKey: [...approvalsKey, "list", "parts"],
    queryFn: () => apiFetch<RequestList>("/approvals/list?part=all&per_page=1").then((r) => r.parts),
    enabled,
  });

/** What was decided in the last week, the newest first. */
export const useDecidedLately = (enabled: boolean) =>
  useQuery({
    queryKey: [...approvalsKey, "list", "lately"],
    queryFn: () => {
      const q = new URLSearchParams([["part", "all"], ["f.status", "approved"], ["f.status", "denied"], ["f.status", "expired"], ["f.closed", "7d"], ["sort", "-closed"], ["per_page", "5"], ["tz", Intl.DateTimeFormat().resolvedOptions().timeZone]]);
      return apiFetch<ServerList<RequestRow>>(`/approvals/list?${q}`);
    },
    enabled,
  });

const pageKey = (id: string) => [...approvalsKey, "page", id] as const;
const at = (id: string) => `/approvals/${encodeURIComponent(id)}`;

export const useRequestPage = (id: string) =>
  useQuery({
    queryKey: pageKey(id),
    queryFn: () => apiFetch<RequestPage>(`${at(id)}/page`),
    enabled: id !== "",
    // Somebody else may answer it while it is being read.
    refetchInterval: (q) => (q.state.data?.status === "pending" ? 30_000 : false),
  });

export interface RequestAnswer {
  id: string;
  answer: "approve" | "decline" | "withdraw";
  /** What the person who asked reads. */
  note?: string;
  /** For calls: how many, and until when. */
  calls?: number;
  until?: string;
}

const body = ({ answer, note, calls, until }: RequestAnswer) => {
  if (answer === "withdraw") return undefined;
  return JSON.stringify(answer === "decline" ? { reason: note } : { note: note || undefined, calls, until });
};

export const answerRequest = (a: RequestAnswer) => apiFetch<RequestPage>(`${at(a.id)}/${a.answer}`, { method: "POST", body: body(a) });

/** What an answer to a request makes out of date. `answered` is its page as it is now. */
export function requestAnswered(qc: QueryClient, answered: RequestPage) {
  qc.setQueryData(pageKey(answered.id), answered);
  void qc.invalidateQueries({ queryKey: approvalsKey, predicate: (q) => q.queryKey[1] !== "page" || q.queryKey[2] !== answered.id });
  // The script a version belongs to, and the runs that waited.
  const { script_id, file } = answered.request;
  for (const id of new Set([script_id, ...(file?.needed_by ?? []).map((n) => n.script_id)])) {
    if (id) void qc.invalidateQueries({ queryKey: one(id) });
  }
  void qc.invalidateQueries({ queryKey: RUNS });
}

export function useAnswerRequest() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: answerRequest,
    onSuccess: (page) => {
      requestAnswered(qc, page);
      refreshWaiting(qc);
    },
  });
}

/** Does what was allowed on a site: puts the release there, makes it public. */
export function useCarryOut() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ site, id }: { site: string; id: string }) => apiFetch(`/sites/${encodeURIComponent(site)}/requests/${encodeURIComponent(id)}/carry-out`, { method: "POST" }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: approvalsKey });
      void qc.invalidateQueries({ queryKey: ["sites"] });
    },
  });
}

/** The answer somebody else gave first. */
export interface FirstAnswer {
  status: ApprovalStatus;
  by: string;
  at: string;
  note?: string;
}

export function answeredBefore(error: unknown): FirstAnswer | undefined {
  if (!(error instanceof ApiError) || error.status !== 409) return undefined;
  const { decided_status, decided_by, decided_at, note } = (error.body ?? {}) as { decided_status?: ApprovalStatus; decided_by?: string; decided_at?: string; note?: string };
  return decided_status && { status: decided_status, by: decided_by ?? "", at: decided_at ?? "", note };
}
