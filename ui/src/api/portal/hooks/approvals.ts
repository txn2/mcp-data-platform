import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "../client";
import { refreshWaiting } from "./waiting";
import { handlersKey } from "./scriptHandlers";
import type { StoredFileKind } from "./fileVersions";
import { scriptsKey } from "./scriptKeys";

// Approvals (#2437, #2494): a request for an administrator's decision. A form
// is served to callers with no session only at a version an administrator
// approved; its owner files the request, and administrators decide every
// request, their own included. The server enforces each rule; the pages only
// hide the controls a caller would be refused.

export type ApprovalStatus = "pending" | "approved" | "denied" | "withdrawn" | "expired";

/** What changed since the version approved before, for the approver. */
export interface ApprovalChanges {
  approved_version: number;
  diff?: string;
  truncated?: boolean;
  added: number;
  removed: number;
}

/** ApprovalKind is the type a list filters requests by. */
export type ApprovalKind = "call" | "handler_version" | "form" | "site" | "application" | "plan" | "file";

/** HandlerAsk is one policy that held a call, and what it said. */
export interface HandlerAsk {
  id: string;
  script: string;
  summary?: string;
}

export interface ApprovalRequest {
  id: string;
  subject_kind: "script_version" | "site_release" | "site_environment" | "call" | "application_environment" | "application" | "script" | "plan" | "file_version";
  purpose:
    | "form_public"
    | "site_promote"
    | "site_public"
    | "site_redirect"
    | "call_allowance"
    | "call_handler"
    | "site_application"
    | "site_folder"
    | "application_identity"
    | "application_rename"
    | "script_rename"
    | "application_release"
    | "plan_send"
    | "file_read";
  kind?: ApprovalKind;
  script_id: string;
  script_name?: string;
  site_release_id?: string;
  site_name?: string;
  /** The application an application_environment or site_application request is about (#2878). */
  application_id?: string;
  application_name?: string;
  /** The environment a site release would serve, or that would become public. */
  target?: string;
  version: number;
  source_sha256: string;
  requester_email: string;
  requester_persona?: string;
  reason?: string;
  changes: ApprovalChanges;
  status: ApprovalStatus;
  decided_by?: string;
  decided_at?: string;
  decision_comment?: string;
  self_approved: boolean;
  created_at: string;
  // A held call's request (#2437): the call as the platform read it, the
  // policies that held it and who they name, and the allowance.
  tool?: string;
  connection?: string;
  operation?: string;
  arguments?: Record<string, unknown>;
  rendering?: string;
  handlers?: HandlerAsk[];
  approvers?: string[];
  calls_asked?: number;
  calls_approved?: number;
  calls_used?: number;
  until?: string;
  // A planned run's request (#2438): the run that waits on it, what it would
  // send, and when the request ends undecided.
  run_id?: string;
  plan?: ApprovalPlan;
  expires_at?: string;
  /** The file version an automation needs approved before it reads it (#2439). */
  file?: ApprovalFile;
}

/** ApprovalFile is the version of a stored file a request is about, and what stands around it now. */
export interface ApprovalFile {
  kind: StoredFileKind;
  id: string;
  reference: string;
  name: string;
  version: number;
  size_bytes: number;
  /** sha256 is left out for an asset. */
  sha256?: string;
  saved_by?: string;
  saved_at: string;
  /** kept is whether the version still exists: one that does not cannot be approved. */
  kept: boolean;
  /** compare_with is the kept version to read this one against. */
  compare_with?: number;
  approved_before?: { version: number; by: string; at?: string };
  /** needed_by are the automations whose runs asked, with how many of them wait. */
  needed_by: { script_id: string; script: string; owner: string; runs: number; waiting: number }[];
}

/** FileApprovalState is where one version of a file stands, for its own page. */
export interface FileApprovalState {
  version: number;
  status: "pending" | "approved" | "denied";
  decided_by?: string;
  decided_at?: string;
  /** request_id is left out for a reader who may not open the request. */
  request_id?: string;
}

/** ApprovalPlan is what a planned run would send: counts, never a body. */
export interface ApprovalPlan {
  /** exact sends the recorded calls; rerun runs the automation again, up to max_calls and max_items. */
  mode: "exact" | "rerun";
  calls: number;
  items: number;
  groups: PlanGroup[];
  max_calls?: number;
  max_items?: number;
  /** kept is whether the recorded calls can be read, and not_kept why not. */
  kept: boolean;
  not_kept?: string;
  result?: PlanResult;
}

/** PlanGroup is one operation's share of a plan. */
export interface PlanGroup {
  kind: "call" | "database" | "output" | "message" | "state" | "other";
  operation: string;
  route?: string;
  connection?: string;
  calls: number;
  items: number;
}

/** PlanResult is what the run that sent an approved plan did. */
export interface PlanResult {
  run_id: string;
  sent: number;
  of: number;
  error?: string;
  next_request_id?: string;
}

/** PlanCall is one recorded call of a plan. */
export interface PlanCall {
  number: number;
  of: number;
  kind: string;
  operation: string;
  route?: string;
  connection?: string;
  items: number;
  arguments: string;
  truncated: boolean;
  files?: Record<string, number>;
}

/** RecentCall is one of a requester's calls of a held call's operation. */
export interface RecentCall {
  at: string;
  /** 0 for a call whose arguments were not kept (#3183). */
  items: number;
  outcome: "ran" | "ran_on_allowance" | "failed" | "held" | "refused";
}

export const approvalsKey = ["approvals"] as const;

/** useApprovals lists the newest requests of one script or one site: the caller's own, or anyone's for an administrator. */
export function useApprovals(filter: { status?: ApprovalStatus | ""; scriptId?: string; site?: string }) {
  const q = new URLSearchParams();
  if (filter.status) q.set("status", filter.status);
  if (filter.scriptId) q.set("script_id", filter.scriptId);
  if (filter.site) q.set("site", filter.site);
  return useQuery({
    queryKey: [...approvalsKey, filter.status ?? "", filter.scriptId ?? "", filter.site ?? ""],
    queryFn: () => apiFetch<ApprovalPage>(`/approvals?${q.toString()}`).then((r) => r.requests),
  });
}

/** ApprovalPage is one page of a list: total is how many requests match in all. */
export interface ApprovalPage {
  requests: ApprovalRequest[];
  count: number;
  total: number;
  page: number;
  per_page: number;
}

/** useApprovalPage reads one page of the caller's requests, or of everyone's for an administrator (#3556). */
export function useApprovalPage(filter: { status: ApprovalStatus | ""; kind: ApprovalKind | ""; page: number; perPage: number }) {
  const q = new URLSearchParams({ page: String(filter.page), per_page: String(filter.perPage) });
  if (filter.status) q.set("status", filter.status);
  if (filter.kind) q.set("kind", filter.kind);
  return useQuery({
    queryKey: [...approvalsKey, "page", filter.status, filter.kind, filter.page, filter.perPage],
    queryFn: () => apiFetch<ApprovalPage>(`/approvals?${q.toString()}`),
    placeholderData: keepPreviousData,
  });
}

/**
 * useApproval reads one request the caller may read, whatever its status: the
 * one an approval email links to (#2725). A request they may not read answers
 * 404, the same as one that does not exist.
 */
export function useApproval(id: string) {
  return useQuery({
    queryKey: [...approvalsKey, "one", id],
    queryFn: () => apiFetch<ApprovalRequest>(`/approvals/${encodeURIComponent(id)}`),
    enabled: !!id,
    retry: false,
  });
}

/** RECENT_DECISION_DAYS is how far back the Pending list's empty state looks (#2725). */
export const RECENT_DECISION_DAYS = 7;

/** useRecentDecisions lists the requests decided in the last days, most recent first, under the caller's read rule. */
export function useRecentDecisions(enabled: boolean, days = RECENT_DECISION_DAYS) {
  return useQuery({
    queryKey: [...approvalsKey, "recent", days],
    queryFn: () => {
      const since = new Date(Date.now() - days * 24 * 60 * 60 * 1000).toISOString();
      return apiFetch<{ requests: ApprovalRequest[]; count: number }>(
        `/approvals?decided_since=${encodeURIComponent(since)}`,
      ).then((r) => r.requests);
    },
    enabled,
  });
}

/** useRequestApproval asks the administrators to approve a version of a form. */
export function useRequestApproval(scriptId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: { version: number; reason: string }) =>
      apiFetch<ApprovalRequest>("/approvals", {
        method: "POST",
        body: JSON.stringify({ script: scriptId, version: input.version, reason: input.reason }),
      }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: approvalsKey }),
  });
}

/** useDecideApproval approves or denies a request, or withdraws one the reader's own run waits on. */
export function useDecideApproval() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: { id: string; decision: "approve" | "deny" | "withdraw"; comment: string; calls?: number; until?: string }) =>
      apiFetch<ApprovalRequest>(`/approvals/${input.id}/decide`, {
        method: "POST",
        body: JSON.stringify({ decision: input.decision, comment: input.comment, calls: input.calls, until: input.until }),
      }),
    onSuccess: (r) => {
      void queryClient.invalidateQueries({ queryKey: approvalsKey });
      void queryClient.invalidateQueries({ queryKey: handlersKey(r.script_id) });
      // The runs that waited on it move on.
      const waited = r.file ? r.file.needed_by.map((n) => n.script_id) : r.subject_kind === "plan" ? [r.script_id] : [];
      for (const id of waited) void queryClient.invalidateQueries({ queryKey: [...scriptsKey, id, "runs"] });
      refreshWaiting(queryClient);
    },
  });
}

/** useFileApprovals reads where each version of a file somebody was asked about stands; a file nobody asked about has none. */
export function useFileApprovals(reference: string) {
  return useQuery({
    queryKey: [...approvalsKey, "files", reference],
    queryFn: () =>
      apiFetch<{ versions: FileApprovalState[] }>(`/approvals/files?reference=${encodeURIComponent(reference)}`).then((r) => r.versions),
    enabled: reference !== "",
    retry: false,
  });
}

/** usePlanCall reads one recorded call of a plan, from 1, while its request waits. */
export function usePlanCall(id: string, n: number, enabled: boolean) {
  return useQuery({
    queryKey: [...approvalsKey, id, "plan", n],
    queryFn: () => apiFetch<PlanCall>(`/approvals/${encodeURIComponent(id)}/plan/${n}`),
    enabled,
    retry: false,
  });
}

/** useRecentCalls reads a held call's requester's calls of its operation in the last day. */
export function useRecentCalls(id: string, enabled: boolean) {
  return useQuery({
    queryKey: [...approvalsKey, id, "calls"],
    queryFn: () => apiFetch<{ data: RecentCall[] }>(`/approvals/${id}/calls`).then((r) => r.data),
    enabled,
  });
}

/** OpenedPreview is a form's preview just opened: the address renders for the caller only. */
export interface OpenedPreview {
  id: string;
  url: string;
  expires_at: string;
}

/** useOpenFormPreview opens a preview of a saved version (the latest for 0) or of the unsaved source. */
export function useOpenFormPreview(scriptId: string) {
  return useMutation({
    mutationFn: (input: { version?: number; source?: string }) =>
      apiFetch<OpenedPreview>(`/scripts/${scriptId}/form-preview`, { method: "POST", body: JSON.stringify(input) }),
  });
}

/** definesForm reports whether source defines form_spec(req) and form_submit(req, values). */
export function definesForm(source: string): boolean {
  return /^def form_spec\(/m.test(source) && /^def form_submit\(/m.test(source);
}
