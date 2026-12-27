
import type { ApprovalStatus } from "@/api/portal/hooks/approvals";
import type { RequestPart } from "@/api/portal/hooks/requests";
import { sayWhen } from "@/lib/values";

// What the pages of approvals call things. What a request asks, and what a yes
// and a no do, are the server's sentences.

export const STATUS: Record<ApprovalStatus, { word: string; help?: string }> = {
  pending: { word: "Waiting for approval", help: "No decision yet" },
  approved: { word: "Approved" },
  denied: { word: "Declined" },
  withdrawn: { word: "Withdrawn", help: "Canceled by the requester or replaced by a newer request" },
  expired: { word: "Expired", help: "No decision before the deadline" },
};

/** Where one request opens (#2907), for the people it names whatever their areas. */
export const requestPath = (id: string): string => `/approvals/${encodeURIComponent(id)}`;
export const REQUEST_PARTS = ["decide", "asked", "all"] as const satisfies RequestPart[];
export const nameOfPart = (part: RequestPart): string => ({ decide: "To decide", asked: "My requests", all: "All requests" })[part];
export const requestsPath = (part: RequestPart): string => (part === "decide" ? "/approvals" : `/approvals#${part}`);

const DAY = 86_400_000;

/** Whether a request ends within a day. */
export const endsSoon = (at: string, now = Date.now()): boolean => new Date(at).getTime() - now < DAY;

/** "in 48 min" */
export const sayTimeLeft = (at: string): string => (new Date(at).getTime() <= Date.now() ? "now" : sayWhen(new Date(at)));

const NEAR = 28;

/** The part of a text where the typed words stand, for a row that says nothing of it otherwise. */
export function nearWords(text: string, typed: string): string {
  const at = typed.toLowerCase().split(/\s+/).map((w) => text.toLowerCase().indexOf(w)).filter((i) => i >= 0);
  const first = Math.min(...at, text.length);
  const from = first > NEAR ? text.lastIndexOf(" ", first - NEAR / 2) + 1 : 0;
  return `${from > 0 ? "…" : ""}${text.slice(from, from + 200)}`;
}
