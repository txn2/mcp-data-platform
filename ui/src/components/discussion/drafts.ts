import type { ThreadEvent } from "@/api/portal/types";
import { readDraft } from "@/lib/drafts";
import type { Ready } from "./attachments";

// Under what a message that is not posted is kept for the person (lib/drafts).

/** A new comment about something. */
export const newDraft = (about: string) => `comment-new:${about}`;
export const replyDraft = (thread: string) => `comment-reply:${thread}`;
/** The changed text of a comment. */
export const editDraft = (event: string) => `comment-change:${event}`;

/** What is kept of a message that is not posted. */
export interface Kept {
  text: string;
  files?: Ready[];
  /** The names of files that were uploaded for it and are gone. */
  lost?: string[];
  /** Of a comment that is changed: the version it was begun from. */
  over?: string;
}

/**
 * The version that the change of a comment was begun from. It is another one
 * than the comment has when it was kept, and the comment changed since. A
 * draft of v1.201.0 names no version, so it is older than any later change.
 */
export function begunFrom(e: Pick<ThreadEvent, "id" | "version" | "edited_at">): string | undefined {
  const kept = readDraft<Kept>(editDraft(e.id));
  if (!kept || e.version === undefined) return e.version;
  const before = Date.parse(kept.at) < Date.parse(e.edited_at ?? "");
  return kept.value.over ?? (before ? "" : e.version);
}
