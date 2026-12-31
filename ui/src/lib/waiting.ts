import { AtSign, BadgeCheck, CircleCheck, Lock, MessageSquare, type LucideIcon } from "lucide-react";

import type { AccessRequest } from "@/api/portal/hooks/accessRequests";
import type { WaitingEntry, WaitingKind, WaitsOn } from "@/api/portal/hooks/waiting";

// The words and the pictures of what waits for a person, for Home and the
// Inbox.

export const WAITING_KINDS: Record<WaitingKind, { one: string; many: string; icon: LucideIcon }> = {
  approval: { one: "Approval", many: "Approvals", icon: BadgeCheck },
  access_request: { one: "Access request", many: "Access requests", icon: Lock },
  feedback: { one: "Feedback", many: "Feedback", icon: MessageSquare },
  mention: { one: "Mention", many: "Mentions", icon: AtSign },
  validation: { one: "Confirm fix", many: "Fixes to confirm", icon: CircleCheck },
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
  if (e.kind === "approval") return e.title;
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
};

/** "Sam Ortiz wants to change it" */
export const sayWhyItWaits = (e: WaitingEntry, who: string): string => WHY[e.kind](e, who);

/** "Feedback, Mentions and Approvals": the kinds that could not be read. */
export function sayMissing(kinds: WaitingKind[]): string {
  const words = kinds.map((k) => WAITING_KINDS[k].many);
  return words.length < 2 ? words.join("") : `${words.slice(0, -1).join(", ")} and ${words[words.length - 1]}`;
}

const ADMINISTRATORS = "administrators";

/** What a queue is called: "Administrators", or the personas whose people may answer. */
export const queueName = (queue = ADMINISTRATORS): string => queue.split(", ").map((q) => (q === ADMINISTRATORS ? "Administrators" : q)).join(" or ");

/** What the Inbox calls the list of a queue. */
export const queueTitle = (queue: string): string => (queue === ADMINISTRATORS ? "Administrator requests" : `Requests for ${queueName(queue)}`);

/** "you", "you and Sam Ortiz", "Administrators": who something waits on (#3600). */
export function sayWaitsOn(on: WaitsOn, me: string, nameOf: (email: string) => string): string {
  if (on.why === "queue") return queueName(on.queue);
  const mine = on.people.some((p) => isMe(p, me));
  const others = on.people.filter((p) => !isMe(p, me)).map(nameOf);
  const all = [mine && "you", ...others].filter(Boolean) as string[];
  return all.length < 2 ? all.join("") : `${all.slice(0, -1).join(", ")} and ${all[all.length - 1]}`;
}

const isMe = (email: string, me: string) => email.toLowerCase() === me.toLowerCase();
export const isHeldBy = (on: WaitsOn, me: string): boolean => on.people.some((p) => isMe(p, me));
/** Whether somebody made it theirs: they took it, or it was handed to them. */
export const isByHand = (on: WaitsOn): boolean => on.why === "taken" || on.why === "handed";
export const firstName = (name: string): string => (name.includes("@") ? name : name.split(" ")[0]!);

/** Why it waits on them: "You own this site." A queue says it by its name. */
export function sayWhyOn(on: WaitsOn, me: string): string {
  const mine = on.people.some((p) => isMe(p, me));
  if (on.why === "asked") return mine ? "You asked for this." : "They asked for this.";
  if (on.why === "owner") return mine ? `You own this ${on.owned}.` : `They own this ${on.owned}.`;
  return on.why === "named" ? "Named as approver." : "";
}
