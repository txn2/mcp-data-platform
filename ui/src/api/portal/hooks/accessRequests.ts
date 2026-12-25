import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { undoChange, type UndoTicket } from "@/api/changes";
import { ApiError, apiFetch } from "../client";
import { refreshWaiting } from "./waiting";

// Asking for access, and answering (#2090, #3306, #3434): to an item, to the
// portal, or to a section of it.

export type AccessTargetType = "asset" | "collection" | "prompt" | "resource";

/** What can be asked for: an item, the portal (no section), or a section of it. */
export type AskTarget = { type: AccessTargetType; id: string } | { type: "portal"; section?: string };

/** To look, to change, or more than the person has in the portal. */
export type AccessWanted = "viewer" | "editor" | "more";

export type AccessRequestStatus = "pending" | "approved" | "declined" | "expired" | "withdrawn";

export interface AccessRequest {
  id: string;
  /** A site is asked for on its own address. */
  target_type: AccessTargetType | "site" | "portal" | "section";
  target_id: string;
  /** The one of a site. */
  environment?: string;
  requester_email: string;
  owner_email: string;
  message?: string;
  wanted?: AccessWanted;
  status: AccessRequestStatus;
  permission?: string;
  /** Why it was declined. */
  reason?: string;
  decided_by?: string;
  decided_at?: string;
  created_at: string;
  expires_at: string;
  target_name?: string;
  /** What it asks for was deleted, so it can only be declined. */
  gone?: boolean;
}

export interface AccessRequestPage {
  has_access: boolean;
  /** The person can change it already. */
  can_edit?: boolean;
  /** Left out where an administrator chose not to show names. */
  name?: string;
  /** Empty when nobody owns it: administrators answer. */
  owner_email: string;
  owner_left?: boolean;
  asked_today?: number;
  can_ask?: boolean;
  pending?: AccessRequest;
  /** The last request that ended. */
  last?: AccessRequest;
}

const pagePath = (t: AskTarget) => {
  if (t.type === "portal") return `/access-requests/portal${t.section ? `?section=${encodeURIComponent(t.section)}` : ""}`;
  return `/${t.type}s/${encodeURIComponent(t.id)}/access-request`;
};
const pageKey = (t: AskTarget) => ["access-request-page", t.type, t.type === "portal" ? (t.section ?? "") : t.id] as const;

/** Whether the reader has access, what they asked for and what they were answered; an error when there is no such thing. */
export function useAskPage(target: AskTarget, enabled = true) {
  return useQuery({
    queryKey: pageKey(target),
    queryFn: () => apiFetch<AccessRequestPage>(pagePath(target)),
    enabled,
    retry: false,
    // The answer comes while the page is open.
    refetchInterval: (q) => (q.state.data?.pending ? 60_000 : false),
  });
}

/** What the request page says for an item; an error when the item does not exist. */
export const useAccessRequestPage = (type: AccessTargetType, id: string, enabled = true) => useAskPage({ type, id }, enabled && id !== "");

export interface Asking {
  message?: string;
  wanted?: AccessWanted;
}

/** Asks for access, and takes it back. */
export function useAskForAccess(target: AskTarget) {
  const qc = useQueryClient();
  const refresh = () => qc.invalidateQueries({ queryKey: pageKey(target) });
  const ask = useMutation({
    mutationFn: ({ message, wanted }: Asking) => {
      const portal = target.type === "portal";
      return apiFetch<AccessRequest>(portal ? "/access-requests/portal" : `/${target.type}s/${encodeURIComponent(target.id)}/access-requests`, {
        method: "POST",
        body: JSON.stringify({ message: message || undefined, wanted, section: portal ? target.section : undefined }),
      });
    },
    // Read again also when it was refused: the access may be there by now, or three were sent today.
    onSettled: refresh,
  });
  const takeBack = useMutation({
    mutationFn: (id: string) => apiFetch<{ undo?: UndoTicket }>(`/access-requests/${encodeURIComponent(id)}`, { method: "DELETE" }),
    onSettled: refresh,
  });
  return { ask, takeBack, refresh };
}

/** The requests waiting on the caller, or on one item. */
export function useAccessRequests(target?: { type: AccessTargetType; id: string }, enabled = true) {
  const qs = target ? `?target_type=${target.type}&target_id=${encodeURIComponent(target.id)}` : "";
  return useQuery({
    queryKey: ["access-requests", target?.type ?? "", target?.id ?? ""],
    queryFn: () => apiFetch<{ requests: AccessRequest[] }>(`/access-requests${qs}`),
    enabled,
  });
}

export interface AccessAnswer {
  id: string;
  /** "grant" is for a part of the portal: the persona was changed already, and the person is told. */
  decision: "viewer" | "editor" | "grant" | "decline";
  /** They read it. */
  reason?: string;
}

export function answerAccess({ id, decision, reason }: AccessAnswer) {
  const body = { viewer: { permission: "viewer" }, editor: { permission: "editor" }, grant: undefined, decline: { reason: reason || undefined } }[decision];
  return apiFetch<AccessRequest & { undo?: UndoTicket }>(`/access-requests/${encodeURIComponent(id)}/${decision === "decline" ? "decline" : "approve"}`, {
    method: "POST",
    body: body && JSON.stringify(body),
  });
}

/** What an answer to a request for access makes out of date, apart from what waits. */
export function accessAnswered(qc: QueryClient) {
  void qc.invalidateQueries({ queryKey: ["access-requests"] });
  void qc.invalidateQueries({ queryKey: ["shares"] });
}

/** Answers a request for access. `undo` of the answer takes it back. */
export function useDecideAccessRequest() {
  const qc = useQueryClient();
  const refresh = () => {
    accessAnswered(qc);
    refreshWaiting(qc);
  };
  return useMutation({
    mutationFn: async (a: AccessAnswer) => {
      const { undo, ...request } = await answerAccess(a);
      return { request, undo: undo && (() => undoChange(undo).finally(refresh)) };
    },
    onSuccess: refresh,
  });
}

/** The answer somebody else gave to a request for access first. */
export function accessAnsweredBefore(error: unknown): { status: AccessRequestStatus; by: string; at: string } | undefined {
  if (!(error instanceof ApiError) || error.status !== 409) return undefined;
  const { outcome, decided_by, decided_at } = (error.body ?? {}) as { outcome?: AccessRequestStatus; decided_by?: string; decided_at?: string };
  return outcome && { status: outcome, by: decided_by ?? "", at: decided_at ?? "" };
}
