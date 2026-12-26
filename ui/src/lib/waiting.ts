import { AtSign, BadgeCheck, CircleCheck, Lightbulb, Lock, MessageSquare, type LucideIcon } from "lucide-react";

import type { AccessRequest } from "@/api/portal/hooks/accessRequests";
import type { WaitingEntry, WaitingKind } from "@/api/portal/hooks/waiting";

// The words and the pictures of what waits for a person, for Home and the
// Inbox.

export const WAITING_KINDS: Record<WaitingKind, { one: string; many: string; icon: LucideIcon }> = {
  approval: { one: "Approval", many: "Approvals", icon: BadgeCheck },
  access_request: { one: "Access request", many: "Access requests", icon: Lock },
  feedback: { one: "Feedback", many: "Feedback", icon: MessageSquare },
  mention: { one: "Mention", many: "Mentions", icon: AtSign },
  validation: { one: "Confirm fix", many: "Fixes to confirm", icon: CircleCheck },
  insight: { one: "Insight", many: "Insights", icon: Lightbulb },
};

/** One row of what waits: its kind and its number, which only together are unique. */
export const waitingId = (e: Pick<WaitingEntry, "kind" | "id">): string => `${e.kind}-${e.id}`;

/** Where an entry is answered: an approval on its own page, everything else in the Inbox. */
export const waitingPath = (e: WaitingEntry): string =>
  e.kind === "approval" ? `/approvals/${encodeURIComponent(e.id)}` : `/feedback?open=${encodeURIComponent(waitingId(e))}#waiting`;

/** Whether it asks for a part of the portal, which no share can give. */
export const asksPortal = (r: AccessRequest): boolean => r.target_type === "portal" || r.target_type === "section";

/** What the entry is about, by name. */
export function waitingName(e: WaitingEntry): string {
  if (e.kind === "access_request" && (e.record as AccessRequest).target_type === "portal") return "More access to the portal";
  if (e.kind === "approval" || e.kind === "insight") return e.title;
  return e.about?.title || e.title;
}

/** Who it comes from. */
export const waitingFrom = (e: WaitingEntry): string => (e.kind === "validation" ? e.conversation?.asked?.by : e.asked_by) ?? "";

function sayAccess(r: AccessRequest, who: string): string {
  if (asksPortal(r)) return `Requested by ${who}`;
  return `${who} wants to ${r.wanted === "editor" ? "edit" : "view"} it`;
}

const WHY: Record<WaitingKind, (e: WaitingEntry, who: string) => string> = {
  approval: (_, who) => `${who} requests your approval`,
  access_request: (e, who) => sayAccess(e.record as AccessRequest, who),
  feedback: ({ conversation }, who) => (conversation?.said ? `${who}: “${conversation.said.split("\n")[0]}”` : `${who} commented on it`),
  mention: (_, who) => `${who} mentioned you`,
  validation: (_, who) => `${who} asks you to confirm the fix`,
  insight: (_, who) => `Suggested by ${who}`,
};

/** "Sam Ortiz wants to change it" */
export const sayWhyItWaits = (e: WaitingEntry, who: string): string => WHY[e.kind](e, who);

/** "Feedback, Mentions and Insights": the kinds that could not be read. */
export function sayMissing(kinds: WaitingKind[]): string {
  const words = kinds.map((k) => WAITING_KINDS[k].many);
  return words.length < 2 ? words.join("") : `${words.slice(0, -1).join(", ")} and ${words[words.length - 1]}`;
}
