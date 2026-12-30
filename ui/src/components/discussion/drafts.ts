// Under what a message that is not posted is kept for the person (lib/drafts).

/** A new comment about something. */
export const newDraft = (about: string) => `comment-new:${about}`;
export const replyDraft = (thread: string) => `comment-reply:${thread}`;
/** The changed text of a comment. */
export const editDraft = (event: string) => `comment-change:${event}`;
