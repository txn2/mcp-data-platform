import type { PlatformFeedbackStatus } from "@/api/admin/hooks";

// How a post's status reads and is tinted on the Platform feedback pages.

export const STATUS_LABELS: Record<PlatformFeedbackStatus, string> = {
  open: "Open",
  planned: "Planned",
  done: "Shipped",
  declined: "Declined",
};

export function statusVariant(status: string): "info" | "success" | "muted" | "secondary" {
  switch (status) {
    case "open":
      return "info";
    case "planned":
      return "secondary";
    case "done":
      return "success";
    default:
      return "muted";
  }
}

export function statusLabel(status: string): string {
  return STATUS_LABELS[status as PlatformFeedbackStatus] ?? status;
}

/** deliveryLabel is how a channel's send reads: Sent, Failed or Waiting. */
export function deliveryLabel(status: string): { label: string; variant: "success" | "danger" | "muted" } {
  if (status === "sent") return { label: "Sent", variant: "success" };
  if (status === "failed") return { label: "Failed", variant: "danger" };
  return { label: "Waiting", variant: "muted" };
}

/** How an improvement's benefit kind reads (#2885). */
export const BENEFIT_LABELS: Record<string, string> = {
  possible: "possible",
  fewer_steps: "fewer steps",
  fewer_calls: "fewer calls",
  fewer_tokens: "fewer tokens",
};

export function benefitLabel(kind: string | undefined): string {
  return kind ? (BENEFIT_LABELS[kind] ?? kind) : "";
}

/**
 * closedLabel is how a post's status reads with what closed it: "Shipped in
 * v1.172.0" for a done post with a release, the plain status otherwise.
 */
export function closedLabel(post: { status: string; status_release?: string }): string {
  if (post.status === "done" && post.status_release) return `Shipped in ${post.status_release}`;
  return statusLabel(post.status);
}

/** The short title of a post's page, which shows its text once (#2923). */
export function postHeading(post: { kind?: string; tool: string }): string {
  if (post.kind === "improvement") return post.tool ? `Improvement to ${post.tool}` : "Improvement";
  return post.tool ? `Blocked on ${post.tool}` : "Blocked";
}

/** What a post says first: an improvement's observation, a block's goal. */
export function postTitle(post: { kind?: string; observed?: string; trying_to: string }): string {
  return post.kind === "improvement" ? (post.observed ?? "") : post.trying_to;
}

/** postsPerPrompt is posts as a share of prompts shown, "" when none were shown. */
export function postsPerPrompt(posts: number, shown: number): string {
  if (shown <= 0) return "";
  return `${Math.round((posts / shown) * 100)}%`;
}

/** plural is a count with its noun: "1 report", "7 reports". */
export function plural(n: number, noun: string): string {
  return `${n.toLocaleString()} ${noun}${n === 1 ? "" : "s"}`;
}
