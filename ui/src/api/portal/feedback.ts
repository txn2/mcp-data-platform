/**
 * Feedback thread types (#601): the threads people leave on an asset, a
 * collection, a prompt or a knowledge page, the events on them, and the
 * aggregates the list pages read.
 *
 * They live apart from api/portal/types for the reason api/portal/provenance
 * does: types.ts is a barrel over every portal domain and is held to a line
 * budget, and this is the largest block in it that nothing else in the file
 * refers to.
 */

export type ThreadKind =
  | "comment"
  | "question"
  | "correction"
  | "rating"
  | "approval"
  | "rejection"
  | "suggestion";

export type ThreadTargetType =
  | "asset"
  | "collection"
  | "prompt"
  | "knowledge_page"
  // A topic of the Discussions of a project (#3597).
  | "project"
  | "standalone";

export type ThreadStatus =
  | "open"
  | "answered"
  | "resolved"
  | "wont_fix"
  | "acknowledged";

export type ThreadEventType =
  | "comment"
  | "status_change"
  | "resolution"
  | "rating"
  | "approval"
  | "rejection"
  | "validation_request"
  | "validation_result"
  | "insight_linked"
  | "changeset_linked"
  | "visibility_change";

export type ValidationState = "none" | "pending" | "validated" | "disputed";

// A W3C-style text-quote anchor (markdown/plaintext) or a collection section
// anchor. null means the thread is object-level (the whole target).
export interface TextQuoteAnchor {
  type: "text_quote";
  exact: string;
  prefix?: string;
  suffix?: string;
}
export interface SectionAnchor {
  type: "section";
  section_id: string;
}
export type ThreadAnchor = TextQuoteAnchor | SectionAnchor;

export interface Thread {
  id: string;
  kind: ThreadKind;
  target_type: ThreadTargetType;
  asset_id?: string;
  collection_id?: string;
  prompt_id?: string;
  knowledge_page_id?: string;
  project_id?: string;
  anchor?: ThreadAnchor;
  target_version?: number;
  title?: string;
  author_id: string;
  author_email: string;
  status: ThreadStatus;
  requires_resolution: boolean;
  validation_state: ValidationState;
  insight_id?: string;
  created_at: string;
  updated_at: string;
  deleted_at?: string;
  /** Who sees the thread (#2227): internal is the organization's own people. */
  visibility?: ThreadVisibility;
  /** What the reader may do with it (#2908), on a thread read by id. */
  permissions?: ThreadPermissions;
}

/** What the reader may do with a thread (#2908); the routes allow exactly these. */
export interface ThreadPermissions {
  /** The author, the item's owner or editor, an administrator, or on a General
   *  thread a person on the General feedback list. */
  change_status: boolean;
  /** Anyone who may change the status, other than the author, while no
   *  request is waiting. */
  request_validation: boolean;
  /** The author, or an administrator, while a request is waiting. */
  respond_validation: boolean;
}

/** Who a status change's notice reaches, and when: the undo window's close (#2908). */
export interface StatusTold {
  author: boolean;
  others: number;
  at: string;
}

/** A thread after a status change, with who its notice reaches. */
export interface ThreadUpdateResult extends Thread {
  status_notice?: StatusTold;
}

export type ThreadVisibility = "internal" | "shared";

// A thread list row enriched with timeline aggregates.
export interface ThreadWithMeta extends Thread {
  event_count: number;
  last_event_at: string;
  last_event_type?: ThreadEventType;
  /** The first line of the thread's first message (#2513); a thread with no
   *  title is listed by it. */
  first_message?: string;
  /** The target's display name, on the activity feed and the practitioner
   *  and validation worklists. */
  target_label?: string;
}


/** The reactions a message can get. */
export type ReactionKind = "thumbs_up" | "celebrate" | "heart" | "smile" | "eyes" | "thanks";

/** A file that came with a message: its name and a reference, which opens only for who may read it. */
export interface EventFile {
  resource_id: string;
  name: string;
  mime_type?: string;
  size_bytes?: number;
  /** Why it cannot be opened. Left out when it can. */
  unavailable?: "deleted" | "no_access";
}

export interface ThreadEvent {
  id: string;
  thread_id: string;
  event_type: ThreadEventType;
  author_id: string;
  author_email: string;
  body?: string;
  rating?: number;
  parent_event_id?: string;
  metadata?: Record<string, unknown>;
  created_at: string;
  /** When the author last changed the text (#2514). */
  edited_at?: string;
  /** Goes with a change of the text, which is refused when it changed since (#3731). */
  version?: string;
  /** Set on a deleted message, which comes back with no body (#2514). */
  deleted_at?: string;
  /** How the body is written. Plain is a comment on a work item from before they were Markdown (#3596). */
  format?: "markdown" | "plain";
  files?: EventFile[];
  /** On a deleted message, how many of its files are still in Resources. */
  files_kept?: number;
  /** Each reaction and who gave it, by address. */
  reactions?: { reaction: ReactionKind; by: string[] }[];
}

// Open-thread counts keyed by target id (for list-page badges).
export type ThreadCounts = Record<string, number>;

// Sign-off aggregation for an artifact (#603): N signed off of M stakeholders.
export interface SignoffSummary {
  signed_off: number;
  stakeholders: number;
}

// A changeset in a thread's resolved knowledge chain (#602).
export interface ThreadChainChangeset {
  id: string;
  target_urn: string;
  change_type: string;
  created_at: string;
  rolled_back: boolean;
}

// The resolved thread -> insight -> changeset chain returned by
// GET /portal/threads/{id}/chain. insight_id is empty until the thread is
// linked to a captured insight; changesets are the applied knowledge sourced
// from that insight.
export interface ThreadChain {
  thread_id: string;
  insight_id?: string;
  changesets: ThreadChainChangeset[];
}

// The discriminated target a feedback panel operates on. Mirrors ShareDialog's
// target union so one panel serves asset/collection/prompt and the standalone
// channel.
export type FeedbackTarget =
  | { type: "asset"; id: string; version?: number }
  | { type: "collection"; id: string }
  | { type: "prompt"; id: string }
  | { type: "knowledge_page"; id: string }
  | { type: "project"; id: string }
  | { type: "standalone" };
