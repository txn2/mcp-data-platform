import {
  BadgeCheck, CircleHelp, MessageSquare, MessageSquarePlus, Pencil, Star, ThumbsDown, type LucideIcon,
} from "lucide-react";
import type { ThreadKind, ThreadStatus, ThreadTargetType } from "@/api/portal/types";
import type { Tone } from "@/lib/status";
import { sayWhen } from "@/lib/values";

/** The seven kinds a person can open a thread with, and what each is for. */
export const THREAD_KINDS: { value: ThreadKind; label: string; about: string; icon: LucideIcon }[] = [
  { value: "comment", label: "Comment", about: "Share a remark", icon: MessageSquare },
  { value: "question", label: "Question", about: "Ask for information", icon: CircleHelp },
  { value: "correction", label: "Correction", about: "Report a mistake", icon: Pencil },
  { value: "suggestion", label: "Suggestion", about: "Suggest an improvement", icon: MessageSquarePlus },
  { value: "rating", label: "Rating", about: "Rate with 1 to 5 stars", icon: Star },
  { value: "approval", label: "Approval", about: "Approve this version", icon: BadgeCheck },
  { value: "rejection", label: "Decline", about: "Not ready to use", icon: ThumbsDown },
];

export const KIND_LABEL: Record<ThreadKind, string> = Object.fromEntries(
  THREAD_KINDS.map((k) => [k.value, k.label]),
) as Record<ThreadKind, string>;

export const STATUS_LABEL: Record<ThreadStatus, string> = {
  open: "Open",
  answered: "Answered",
  resolved: "Resolved",
  wont_fix: "Won’t fix",
  acknowledged: "Acknowledged",
};

/** What each status says to the person choosing it. */
export const STATUS_ABOUT: Record<ThreadStatus, string> = {
  open: "Waiting for a response",
  answered: "Someone replied. It can be closed",
  acknowledged: "The owner will work on it",
  resolved: "Done. No more reminders",
  wont_fix: "No change planned. No more reminders",
};

/** Open is not a warning by itself: only a thread that someone must close is, and that is said beside it. */
export const STATUS_TONE: Record<ThreadStatus, Tone> = {
  open: "wait",
  answered: "go",
  acknowledged: "go",
  resolved: "ok",
  wont_fix: "off",
};

/** Where a conversation stands. A topic of a project is open or closed (#3597). */
export const statusWord = (about: ThreadTargetType, status: ThreadStatus): string => (about === "project" && isClosed(status) ? "Closed" : STATUS_LABEL[status]);

/** The statuses in the order they are offered. */
export const STATUSES: ThreadStatus[] = ["open", "answered", "acknowledged", "resolved", "wont_fix"];

export const isClosed = (status: ThreadStatus): boolean => status === "resolved" || status === "wont_fix";

/** A thread the owner is asked to close, and has not. */
export const needsClosing = (t: { requires_resolution: boolean; status: ThreadStatus }): boolean =>
  t.requires_resolution && !isClosed(t.status);

// threadHeading is the line a thread is listed by (#2513): a title it was
// stored with, otherwise the first line of its first message, otherwise its
// kind (a rating left with no words). A thread is never "untitled".
export function threadHeading(t: {
  title?: string;
  first_message?: string;
  kind: ThreadKind;
}): string {
  return t.title?.trim() || t.first_message?.trim() || KIND_LABEL[t.kind] || "Feedback";
}

/** formatRelative writes a stored moment as how long ago it was, or as its day. */
export function formatRelative(iso: string): string {
  const at = new Date(iso);
  return Number.isNaN(at.getTime()) ? "" : sayWhen(at);
}

/** placeOfAddress names what a catalog address stands for: "hive.sales.churn". */
export function placeOfAddress(urn: string): string {
  const inside = /^urn:li:\w+:\((?:urn:li:\w+:[^,]+,)?([^,)]+)/.exec(urn);
  return inside?.[1] ?? urn.replace(/^urn:li:\w+:/, "");
}
