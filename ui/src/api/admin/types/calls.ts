// The call catalog (#1321). A call record is a recorded query or API
// invocation: what ran, what the caller said it was for, and what came of it.
// These shapes mirror internal/platform/callrecord.

/** Which kind of data access the call was. */
export type CallKind = "sql" | "api" | "graphql";

/**
 * What became of the call. Derived on every read from the call's own result,
 * from whatever later cited it, and from what the same session ran afterwards,
 * so it is never stale with respect to the asset or capture that gives it
 * meaning.
 */
export type CallOutcome = "failed" | "satisfied" | "superseded" | "ran";

/** How a record came to be satisfied. */
export type CallSatisfiedBy = "asset" | "export" | "capture";

/** One thing built from a call. */
export interface CallArtifact {
  kind: CallSatisfiedBy;
  id: string;
  name: string;
}

/** One stored file a call sent (#3201): never its name, which the reader's own access gives. */
export interface FileSent {
  /** The part of the form it was; absent when it was the whole body. */
  part?: string;
  reference: string;
  version: number;
  size_bytes: number;
  sha256: string;
}

export interface CallRecord {
  id: string;
  event_id: string;
  reference: string;
  kind: CallKind;
  tool_name: string;
  connection?: string;
  statement?: string;
  method?: string;
  path?: string;
  operation_id?: string;
  targets: string[];
  /** The connection does not keep what callers send (#3183). */
  arguments_not_kept?: boolean;
  files_sent?: FileSent[];
  purpose?: string;
  user_id?: string;
  user_email?: string;
  session_id?: string;
  persona?: string;
  success: boolean;
  error_message?: string;
  duration_ms: number;
  response_chars: number;
  outcome: CallOutcome;
  satisfied_by?: CallSatisfiedBy;
  artifacts?: CallArtifact[];
  reuse_count: number;
  promoted_urn?: string;
  promoted_at?: string;
  promoted_by?: string;
  rejected_at?: string;
  rejected_by?: string;
  rejection_note?: string;
  created_at: string;
}
