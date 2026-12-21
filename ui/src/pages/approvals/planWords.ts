import type { ApprovalPlan, PlanResult } from "@/api/portal/hooks/approvals";

// The counts a planned run (#2438) is described with, in one set of words for
// the request, the queue and the run history.

/** countOf is n of a thing in words: "1 call", "2,500 items". */
export function countOf(n: number, noun: string): string {
  return `${n.toLocaleString("en-US")} ${noun}${n === 1 ? "" : "s"}`;
}

/** planTotals is what a plan would send: "5 calls, 2,500 items". */
export function planTotals(plan: Pick<ApprovalPlan, "calls" | "items">): string {
  return `${countOf(plan.calls, "call")}, ${countOf(plan.items, "item")}`;
}

/** resultWords is how much of an approved plan its run sent: "all 5 calls",
 * "3 of 5 calls", or a count, for a run that needed fewer than were approved. */
export function resultWords(r: PlanResult): string {
  if (r.error) return `${r.sent.toLocaleString("en-US")} of ${countOf(r.of, "call")}`;
  return r.sent === r.of && r.of > 1 ? `all ${countOf(r.of, "call")}` : countOf(r.sent, "call");
}
