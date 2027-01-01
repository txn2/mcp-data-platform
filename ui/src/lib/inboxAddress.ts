/** The page of the Inbox. */
export const INBOX = "/feedback";
/** The part of its address that names the conversation open beside the list. */
export const THREAD = "thread";

/** The conversation that an address of the Inbox opens, or "". `#thread-<id>` is how every email sent so far names one. */
export const conversationIn = ({ searchParams, hash }: URL): string => searchParams.get(THREAD) || (/^#thread-([A-Za-z0-9_-]+)$/.exec(hash)?.[1] ?? "");
